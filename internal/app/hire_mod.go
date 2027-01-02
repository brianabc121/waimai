package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Jobs and the messages of the conversations in the community's queue
// (docs/SECONDHAND_JOBS_DESIGN.md §8): reports with the reasons of a job,
// hidden at two points (stricter than a post, §8.3); a job taken down
// closes its applications; the platform can stop a store posting jobs
// (§8.6); and the rounds of the worker: jobs ending, reminders, the
// morning round-up, interviews soon, and what is kept no longer.

var (
	jobReasons = []string{"fee", "place", "pay", "discrim", "harass", "scam", "impersonate", "filled", "other"}
	// video: what a video shows is not fit (视频内容不当, docs/CHAT_VIDEO_DESIGN.md §11)
	dealReasons = []string{"scam", "harass", "sexual", "privacy", "video", "other"}
	// the rule of the community a reason of a job or a message is about
	hireReasonRule = map[string]int{"fee": 3, "place": 3, "scam": 3, "pay": 3, "discrim": 1, "harass": 2, "sexual": 1, "privacy": 2, "filled": 5,
		"banned": 1, "fake": 3, "untrue": 3, "sold": 5, "impersonate": 3, "video": 1}
)

// loadJobTarget reads a job as the queue handles it.
func loadJobTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	var title, body, payNote string
	var photos []byte
	err := q.QueryRow(ctx, `SELECT status, held, coalesce(branch_id, 0), coalesce(brand_id, 0), coalesce(customer_id, 0), title, pay_note, body, photos, created_at
		FROM hire_posts WHERE id=$1`+forUpdate, t.ID).
		Scan(&t.Status, &t.Held, &t.BranchID, &t.BrandID, &t.CustomerID, &title, &payNote, &body, &photos, &t.At)
	if err != nil {
		return err
	}
	t.Author = "brand"
	if t.CustomerID != 0 { // a person's job (OPEN_HIRING_DESIGN §4.2)
		t.Author = "customer"
	}
	t.Body = strings.TrimSpace(title + "\n" + payNote + "\n" + body)
	_ = json.Unmarshal(photos, &t.Media)
	return nil
}

// loadDealTarget reads a message of a conversation: its writer is the
// customer, or the store (the other side of an application).
func loadDealTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	var sender, kind string
	var customerID, branchID, sellerID int64
	err := q.QueryRow(ctx, `SELECT m.status, m.sender, m.body, m.sent_at, t.customer_id, coalesce(t.branch_id, 0), coalesce(t.seller_id, 0), m.thread_id,
			m.sealed, t.kind
		FROM deal_messages m JOIN deal_threads t ON t.id = m.thread_id WHERE m.id=$1`+forUpdate, t.ID).
		Scan(&t.Status, &sender, &t.Body, &t.At, &customerID, &branchID, &sellerID, &t.PostID, &t.sealed, &kind)
	if err != nil {
		return err
	}
	t.sealedTable = "deal_messages"
	// two group mates in private (dm.go): a mute for it is the community's,
	// not the market's
	t.DM = kind == "member"
	// a home's conversation: a mute for it is 停用房源 (homes_admin.go)
	t.House = kind == "house"
	// 黄页 站内咨询 (yp_ask.go): a mute for it is the community's too
	t.Yp = kind == "yp"
	// an account of the platform's private chat (ops_chat.go): the community's too
	t.Ops = kind == "ops"
	t.Market = sellerID != 0 && !t.DM && !t.House && !t.Yp && !t.Ops
	switch {
	case sender == "customer":
		t.Author, t.CustomerID = "customer", customerID
	case branchID != 0:
		t.Author, t.BranchID = "brand", branchID
	default:
		t.Author, t.CustomerID = "customer", sellerID
	}
	return nil
}

// setHireStatus moves a job or a message: out again, hidden, taken down. A
// job taken down ends the applications still going (§8.6).
func setHireStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	if t.Kind == "deal" {
		s := status
		if s != "removed" {
			s = "published"
		}
		_, err := q.Exec(ctx, `UPDATE deal_messages SET status=$2 WHERE id=$1`, t.ID, s)
		t.Status = s
		return err
	}
	extra := ""
	switch status {
	case "published":
		// one held goes out now: its days start now
		extra = `, held=false, gone_at=NULL, published_at=coalesce(published_at, now()),
			expires_at = CASE WHEN published_at IS NULL THEN greatest(expires_at, now() + (expires_at - created_at)) ELSE expires_at END`
	case "removed", "deleted":
		extra = ", gone_at=now()"
	}
	if _, err := q.Exec(ctx, `UPDATE hire_posts SET status=$2`+extra+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	if status == "published" {
		// a one-off job held runs to its last day, never past it (review 5b80f72 B25-5)
		end, err := jobGigEnds(ctx, q, t.ID)
		if err != nil {
			return err
		}
		if !end.IsZero() {
			if _, err := q.Exec(ctx, `UPDATE hire_posts SET expires_at = least(expires_at, $2) WHERE id=$1`, t.ID, end); err != nil {
				return err
			}
		}
	}
	t.Status = status
	if status == "removed" {
		if _, err := q.Exec(ctx, `WITH x AS (UPDATE hire_applications SET status='closed', updated_at=now()
				WHERE post_id=$1 AND status IN ('new', 'seen', 'talking', 'interview') RETURNING id)
			UPDATE deal_threads SET closes_at = now() + interval '30 days' WHERE (application_id IN (SELECT id FROM x)
				OR application_id IN (SELECT id FROM hire_applications WHERE post_id=$1 AND status='asking'))
				AND (closes_at IS NULL OR closes_at > now() + interval '30 days')`, t.ID); err != nil {
			return err
		}
	}
	return nil
}

// jobOut is a held job going out: the store hears it passed.
func (a *App) jobOut(ctx context.Context, tx pgx.Tx, t *modTarget) error {
	var title string
	var published *time.Time
	if err := tx.QueryRow(ctx, `SELECT title, published_at FROM hire_posts WHERE id=$1`, t.ID).Scan(&title, &published); err != nil {
		return err
	}
	if err := setHireStatus(ctx, tx, t, "published"); err != nil {
		return err
	}
	if published != nil {
		return nil
	}
	if t.CustomerID != 0 {
		return tell(ctx, tx, t.CustomerID, Message{Kind: "jobs", Title: "你的职位已通过审核", TitleEn: "Your job is up", Body: title, BodyEn: title,
			Link: "/me/hiring", Key: "jobs.passed", Args: map[string]string{"title": title}})
	}
	return enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: t.BranchID,
		Text: fmt.Sprintf("你的职位“%s”已通过平台审核，顾客现在能看到了。", title)})
}

// hireTargetText is how a job or a message is named in a notice to the store.
func hireTargetText(t *modTarget) (what, where string) {
	if t.Kind == "deal" && t.DM {
		return "群友私聊里的消息", "私聊"
	}
	if t.Kind == "deal" && t.Market {
		return "买卖会话里的消息", "二手"
	}
	if t.Kind == "deal" && t.Yp {
		return "黄页咨询里的消息", "黄页"
	}
	if t.Kind == "deal" && t.House {
		return "房屋会话里的消息", "房源"
	}
	if t.Kind == "deal" && t.Ops {
		return "平台运营号私聊里的消息", "私聊"
	}
	if t.Kind == "deal" {
		return "应聘会话里的消息", "招聘"
	}
	return "职位", "招聘"
}

// jobModContent reads a job or a message for the platform (§12).
func (a *App) hireModContent(ctx context.Context, kind string, id int64, out *ModContent) (customerID, brandID, branchID int64, err error) {
	switch kind {
	case "job":
		var title, cat, unit, cur, payNote, body string
		var lo, hi int64
		var photos []byte
		var flags []string
		err = a.DB.QueryRow(ctx, `SELECT status, title, category, pay_min, pay_max, pay_unit, currency, pay_note, body, lang, photos, coalesce(published_at, created_at),
				coalesce(branch_id, 0), coalesce(brand_id, 0), coalesce(customer_id, 0), flags FROM hire_posts WHERE id=$1`, id).
			Scan(&out.Status, &title, &cat, &lo, &hi, &unit, &cur, &payNote, &body, &out.Lang, &photos, &out.At, &branchID, &brandID, &customerID, &flags)
		if isNoRows(err) {
			out.Gone = true
			return 0, 0, 0, nil
		}
		if err != nil {
			return
		}
		out.Body = strings.TrimSpace(fmt.Sprintf("【%s】%s\n%s %d–%d / %s %s\n%s", cat, title, cur, lo/100, hi/100, unit, payNote, body))
		_ = json.Unmarshal(photos, &out.Media)
		out.Link = fmt.Sprintf("/jobs/%d", id)
		out.Flags = flags
	case "deal":
		var thread, sellerID, listingID int64
		var sender, kind, threadKind string
		var data []byte
		var sealed []byte
		err = a.DB.QueryRow(ctx, `SELECT m.status, m.body, m.lang, m.sent_at, m.thread_id, m.sender, m.kind, m.data, t.customer_id, coalesce(t.branch_id, 0),
				coalesce(t.seller_id, 0), coalesce(t.listing_id, 0), m.sealed, t.kind
			FROM deal_messages m JOIN deal_threads t ON t.id = m.thread_id WHERE m.id=$1`, id).
			Scan(&out.Status, &out.Body, &out.Lang, &out.At, &thread, &sender, &kind, &data, &customerID, &branchID, &sellerID, &listingID, &sealed, &threadKind)
		if isNoRows(err) {
			out.Gone = true
			return 0, 0, 0, nil
		}
		if err != nil {
			return
		}
		out.Body = a.words(ctx, "deal_messages", id, out.Body, sealed)
		// the platform reads the conversation of a report (§8.4)
		msgs, e := a.dealMessages(ctx, a.DB, thread, "platform", 0)
		if e != nil {
			return 0, 0, 0, e
		}
		if threadKind == "member" {
			// two group mates in private: the platform reads what was
			// reported of it, not the conversation (docs/USER_GROUP_DESIGN.md §21)
			out.DM = true
			rs, e := a.DB.Query(ctx, `SELECT DISTINCT r.target_id FROM content_reports r JOIN deal_messages m ON m.id = r.target_id
				WHERE r.target_kind = 'deal' AND m.thread_id = $1`, thread)
			if e != nil {
				return 0, 0, 0, e
			}
			reported, e := scanIDs(rs)
			if e != nil {
				return 0, 0, 0, e
			}
			msgs = slices.DeleteFunc(msgs, func(m DealMessage) bool { return !slices.Contains(reported, m.ID) && m.ID != id })
		}
		out.Thread = msgs
		if kind == "photo" {
			var ph PostPhoto
			_ = json.Unmarshal(data, &ph)
			if ph.URL != "" {
				out.Media = append(out.Media, PostMedia{URL: ph.URL, W: ph.W, H: ph.H})
			}
		}
		if kind == "video" {
			// opened for the platform as it was reported (videos_deal.go)
			var vd struct {
				Token string `json:"token"`
				Sec   int    `json:"sec"`
				W     int    `json:"w"`
				H     int    `json:"h"`
			}
			_ = json.Unmarshal(data, &vd)
			if vd.Token != "" {
				u := "/api/v1/chat-media/" + vd.Token
				out.Media = append(out.Media, PostMedia{T: "video", URL: u, Poster: u + "/poster", W: vd.W, H: vd.H, Secs: vd.Sec})
			}
		}
		if listingID != 0 {
			out.Link = fmt.Sprintf("/market/%d", listingID)
		}
		if threadKind == "house" {
			var code string
			if err := a.DB.QueryRow(ctx, `SELECT h.code FROM deal_threads t JOIN house_listings h ON h.id = t.house_id WHERE t.id=$1`, thread).Scan(&code); err == nil {
				out.Link = "/homes/" + code
			}
		}
		switch {
		case sender == "customer":
			branchID = 0
		case sellerID != 0:
			customerID, branchID = sellerID, 0
		default:
			customerID = 0
			if e := a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, branchID).Scan(&brandID); e != nil && !isNoRows(e) {
				return 0, 0, 0, e
			}
		}
	}
	return
}

// ---- reports ----

// ReportHire puts a customer's report on a job, or a side's report on a
// message of a conversation (§8.5).
func (a *App) ReportHire(ctx context.Context, who Reporter, in ReportIn) error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	switch in.Kind {
	case "job":
		if !slices.Contains(jobReasons, in.Reason) || who.CustomerID == 0 {
			return ErrValidation("pick a reason")
		}
	case "deal":
		if !slices.Contains(dealReasons, in.Reason) {
			return ErrValidation("pick a reason")
		}
	case "listing":
		if !slices.Contains(listingReasons, in.Reason) || who.CustomerID == 0 {
			return ErrValidation("pick a reason")
		}
	case "house": // homes_contact.go
		if !slices.Contains(houseReasons, in.Reason) || who.CustomerID == 0 {
			return ErrValidation("pick a reason")
		}
	case "house_want": // homes_wants.go
		if !slices.Contains(houseWantReasons, in.Reason) || who.CustomerID == 0 {
			return ErrValidation("pick a reason")
		}
	case "review":
		if !slices.Contains(reviewReasons, in.Reason) || who.CustomerID == 0 {
			return ErrValidation("pick a reason")
		}
	default:
		return ErrValidation("unknown kind")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return a.reportIn(ctx, tx, rules, who, in, false) })
}

// reportIn is ReportHire in the caller's transaction, once its reason and
// note are checked; always: whatever they reported today (what a visit
// showed, homes_viewings.go).
func (a *App) reportIn(ctx context.Context, tx pgx.Tx, rules ChannelRules, who Reporter, in ReportIn, always bool) error {
	t, err := a.loadTarget(ctx, tx, in.Kind, in.ID, true)
	if err == ErrNotFound {
		return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
	}
	if err != nil {
		return err
	}
	weight := 1.0
	if in.Kind == "job" || in.Kind == "listing" || in.Kind == "house" || in.Kind == "house_want" {
		if t.Status != "published" && t.Status != "folded" || t.CustomerID != 0 && t.CustomerID == who.CustomerID {
			return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
		}
		knows := `EXISTS (SELECT 1 FROM hire_applications WHERE customer_id=$1 AND post_id=$2)`
		if in.Kind == "listing" {
			knows = `EXISTS (SELECT 1 FROM deal_threads WHERE customer_id=$1 AND listing_id=$2)`
		}
		if in.Kind == "house" {
			knows = `EXISTS (SELECT 1 FROM deal_threads WHERE customer_id=$1 AND house_id=$2)`
		}
		if in.Kind == "house_want" {
			// one who answered it with a home of theirs
			knows = `EXISTS (SELECT 1 FROM house_want_answers WHERE customer_id=$1 AND want_id=$2)`
		}
		var today int
		var hasOrder, applied bool
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM content_reports WHERE customer_id=$1 AND created_at > now() - interval '1 day'),
					EXISTS (SELECT 1 FROM orders o WHERE o.customer_id=$1 AND o.fulfillment_status IN ('delivered', 'picked_up', 'dined')),
					`+knows, who.CustomerID, in.ID).Scan(&today, &hasOrder, &applied); err != nil {
			return err
		}
		if today >= reportsPerDay && !always {
			return errDailyLimit("reports", reportsPerDay)
		}
		// someone who applied knows the job; someone who never ordered nor applied counts half
		if !hasOrder && !applied {
			weight = 0.5
		}
	} else if in.Kind == "review" {
		// only the one it is about reports a review (§6.7)
		var to int64
		if err := tx.QueryRow(ctx, `SELECT to_id FROM market_reviews WHERE id=$1`, in.ID).Scan(&to); err != nil {
			return err
		}
		if to != who.CustomerID || t.Status != "published" {
			return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
		}
	} else {
		// a message of the other side of one of the reporter's conversations
		var thread, customerID, branchID, sellerID int64
		var sender string
		if err := tx.QueryRow(ctx, `SELECT m.thread_id, m.sender, t.customer_id, coalesce(t.branch_id, 0), coalesce(t.seller_id, 0) FROM deal_messages m
				JOIN deal_threads t ON t.id = m.thread_id WHERE m.id=$1`, in.ID).Scan(&thread, &sender, &customerID, &branchID, &sellerID); err != nil {
			return err
		}
		mine := (who.CustomerID != 0 && who.CustomerID == customerID && sender == "other") || (who.BranchID != 0 && who.BranchID == branchID && sender == "customer") ||
			(who.CustomerID != 0 && who.CustomerID == sellerID && sender == "customer")
		if !mine {
			return Err(http.StatusNotFound, "NOT_FOUND", "nothing to report")
		}
	}
	var reportID int64
	err = tx.QueryRow(ctx, `INSERT INTO content_reports (target_kind, target_id, customer_id, branch_id, reason, note, weight)
			VALUES ($1,$2,nullif($3,0),nullif($4,0),$5,$6,$7) ON CONFLICT DO NOTHING RETURNING id`,
		in.Kind, in.ID, who.CustomerID, who.BranchID, in.Reason, in.Note, weight).Scan(&reportID)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	priority := 2
	if in.Kind == "deal" && (in.Reason == "scam" || in.Reason == "privacy") || in.Kind == "job" && (in.Reason == "fee" || in.Reason == "scam" || in.Reason == "impersonate") ||
		in.Kind == "listing" && (in.Reason == "banned" || in.Reason == "scam") || in.Kind == "house" && slices.Contains(houseFoldReasons, in.Reason) {
		priority = 1
	}
	caseID, err := openCase(ctx, tx, caseIn{Kind: in.Kind, ID: in.ID, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "report",
		Priority: priority, Score: weight})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE content_reports SET case_id=$2 WHERE id=$1`, reportID, caseID); err != nil {
		return err
	}
	if in.Kind == "deal" || in.Kind == "review" {
		return nil
	}
	if in.Kind == "house" {
		// folded by people, not by a score (FY63)
		return houseReported(ctx, tx, t, caseID)
	}
	if in.Kind == "house_want" {
		return houseWantReported(ctx, tx, t, caseID)
	}
	var score float64
	if err := tx.QueryRow(ctx, `SELECT report_score FROM moderation_cases WHERE id=$1`, caseID).Scan(&score); err != nil {
		return err
	}
	fold := rules.JobFoldScore
	if in.Kind == "listing" {
		fold = rules.MarketFoldScore
	}
	if t.Status == "published" && score >= fold {
		if err := setTargetStatus(ctx, tx, t, "folded"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE moderation_cases SET priority=1 WHERE id=$1`, caseID)
		return err
	}
	return nil
}

// ---- stopping a store ----

// HireStore is a store as the platform's page "招聘门店" lists it (§12).
type HireStore struct {
	BranchID int64      `json:"branch_id"`
	Name     string     `json:"name"`
	Merchant string     `json:"merchant"`
	Country  string     `json:"country"`
	City     string     `json:"city"`
	Open     int        `json:"open"`
	Total    int        `json:"total"`
	Applies  int        `json:"applies"`
	Hired    int        `json:"hired"`
	Reports  int        `json:"reports"`
	Removed  int        `json:"removed"`
	OffUntil *time.Time `json:"off_until,omitempty"`
	Forever  bool       `json:"off_forever,omitempty"`
	Last     *time.Time `json:"last_post_at,omitempty"`
	// HireOnly: a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §9),
	// of Industry
	HireOnly bool   `json:"hire_only"`
	Industry string `json:"industry"`
	// Flags: the merchant's warning signs not cleared yet (the new stores'
	// patrol: same network, a brand's name, ...), shown as risk tags
	Flags []string `json:"flags"`
}

// HireStores lists the merchants that posted jobs, those hiring first.
func (a *App) HireStores(ctx context.Context, q, filter string) ([]HireStore, error) {
	where := ""
	switch filter {
	case "", "all":
	case "open":
		where = ` AND s.open > 0`
	case "reported":
		where = ` AND s.reports > 0`
	case "off":
		where = ` AND b.hire_off_until > now()`
	case "hire_only":
		where = ` AND 'hire' = ANY (b.service_modes)`
	default:
		return nil, ErrValidation("unknown filter")
	}
	rows, err := a.DB.Query(ctx, `WITH s AS (
			SELECT j.branch_id,
				count(*) FILTER (WHERE j.status='published' AND j.phase='open' AND j.expires_at > now()) AS open,
				count(*) AS total, sum(j.applies) AS applies, max(j.created_at) AS last,
				count(*) FILTER (WHERE j.status='removed') AS removed,
				(SELECT count(*) FROM hire_applications x WHERE x.branch_id = j.branch_id AND x.status='hired') AS hired,
				(SELECT count(*) FROM content_reports r JOIN hire_posts p ON p.id = r.target_id
					WHERE r.target_kind='job' AND p.branch_id = j.branch_id AND r.created_at > now() - interval '30 days') AS reports
			FROM hire_posts j WHERE j.status <> 'deleted' GROUP BY j.branch_id)
		SELECT b.id, b.name, m.name, coalesce(b.country_code, ''), b.city, s.open, s.total, coalesce(s.applies, 0), s.hired, s.reports, s.removed,
			b.hire_off_until, s.last, 'hire' = ANY (b.service_modes), b.business_type,
			ARRAY(SELECT DISTINCT f.kind FROM merchant_flags f WHERE f.merchant_id = m.id AND f.cleared_at IS NULL ORDER BY f.kind)
		FROM s JOIN branches b ON b.id = s.branch_id JOIN merchants m ON m.id = b.merchant_id
		WHERE ($1 = '' OR b.name ILIKE '%' || $1 || '%' OR m.name ILIKE '%' || $1 || '%')`+where+`
		ORDER BY (b.hire_off_until > now()) DESC NULLS LAST, s.reports DESC, s.open DESC, s.last DESC LIMIT 300`, strings.TrimSpace(q))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (HireStore, error) {
		var s HireStore
		var bt string
		err := r.Scan(&s.BranchID, &s.Name, &s.Merchant, &s.Country, &s.City, &s.Open, &s.Total, &s.Applies, &s.Hired, &s.Reports, &s.Removed, &s.OffUntil, &s.Last,
			&s.HireOnly, &bt, &s.Flags)
		s.Industry = IndustryOf(bt)
		if s.OffUntil != nil {
			if !s.OffUntil.After(time.Now()) {
				s.OffUntil = nil
			} else if s.OffUntil.Year() >= 9000 {
				s.OffUntil, s.Forever = nil, true
			}
		}
		return s, err
	})
}

// HireOffIn stops a store posting jobs: 7 or 30 days, or for ever (-1).
type HireOffIn struct {
	Days int    `json:"days"`
	Rule int    `json:"rule"`
	Note string `json:"note"`
}

// StopHiring stops a store posting jobs; what it is hiring for leaves the
// channel, ordering goes on (§8.6). The store hears why and how to appeal.
func (a *App) StopHiring(ctx context.Context, actor AdminActor, branchID int64, in HireOffIn) error {
	in.Note = strings.TrimSpace(in.Note)
	if in.Days != 7 && in.Days != 30 && in.Days != -1 {
		return ErrValidation("7 or 30 days, or for ever")
	}
	if in.Rule < 1 || in.Rule > 6 {
		in.Rule = 3
	}
	if utf8.RuneCountInString(in.Note) > 500 {
		return ErrValidation("the note is at most 500 characters")
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var until time.Time
		err := tx.QueryRow(ctx, `UPDATE branches SET hire_off_until = CASE WHEN $2 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
				ELSE greatest(coalesce(hire_off_until, now()), now() + make_interval(days => $2)) END
			WHERE id=$1 AND deleted_at IS NULL RETURNING hire_off_until`, branchID, in.Days).Scan(&until)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO moderation_actions (kind, branch_id, target_kind, target_id, excerpt, rule, until, days, note, by_admin)
			VALUES ('hire_off', $1, 'job', 0, '', $2, $3, $4, $5, $6)`, branchID, in.Rule, until, in.Days, in.Note, actor.ID); err != nil {
			return err
		}
		text := fmt.Sprintf("你的门店被平台停用招聘 %d 天：在招的职位暂时不显示，也不能发新职位，接单不受影响。原因：违反社区规范第 %d 条。", in.Days, in.Rule)
		if in.Days < 0 {
			text = fmt.Sprintf("你的门店被平台永久停用招聘：在招的职位不再显示，也不能发新职位，接单不受影响。原因：违反社区规范第 %d 条。", in.Rule)
		}
		if in.Note != "" {
			text += "说明：" + in.Note + "。"
		}
		text += fmt.Sprintf("觉得处理错了，可以在 %d 天内到“员工 → 招聘”里申诉。", rules.AppealDays)
		if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: branchID, Text: text}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "hire.off", "branch", branchID, in)
	})
}

// ResumeHiring lets a store post jobs again.
func (a *App) ResumeHiring(ctx context.Context, actor AdminActor, branchID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET hire_off_until=NULL WHERE id=$1 AND hire_off_until IS NOT NULL`, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE branch_id=$1 AND kind='hire_off' AND lifted_at IS NULL`, branchID); err != nil {
			return err
		}
		if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: branchID, Text: "平台已恢复你的门店招聘：在招的职位重新显示，也可以发新职位了。"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "hire.on", "branch", branchID, nil)
	})
}

// StoreHireActions are the platform's decisions about the store's jobs and
// its hiring, with their appeals, for the store's page.
func (a *App) StoreHireActions(ctx context.Context, branchID int64) ([]ModAction, error) {
	list, err := a.modActions(ctx, `m.branch_id=$1 AND (m.target_kind = 'job' OR m.target_kind = 'deal' AND NOT `+houseDealActionSQL+` OR m.kind='hire_off')`,
		branchID)
	for i := range list {
		list[i].By, list[i].AppealBy, list[i].Note, list[i].Who = "", "", "", ""
	}
	return list, err
}

// houseDealActionSQL: a decision (m) about a message of a home's conversation.
const houseDealActionSQL = `EXISTS (SELECT 1 FROM deal_messages hdm JOIN deal_threads hdt ON hdt.id = hdm.thread_id
	WHERE hdm.id = m.target_id AND hdt.kind = 'house')`

// StoreHouseActions are the platform's decisions about the store's homes,
// its messages about them and 停用房源, with their appeals (FY68).
func (a *App) StoreHouseActions(ctx context.Context, branchID int64) ([]ModAction, error) {
	list, err := a.modActions(ctx, `m.branch_id=$1 AND (m.target_kind = 'house' OR m.target_kind = 'deal' AND `+houseDealActionSQL+` OR m.kind='house_off')`,
		branchID)
	for i := range list {
		list[i].By, list[i].AppealBy, list[i].Note, list[i].Who = "", "", "", ""
	}
	return list, err
}

// ---- the worker's rounds ----

// HireSweep is the round of the jobs (§16.4), every ten minutes: jobs past
// their days end and their applications close; stores hear three days
// before; applicants hear two hours before an interview; in the store's
// morning, applications waiting more than a day are counted to it once;
// half a year after a job closed the copies of the cards go; the
// conversations past their time are deleted; and those who asked for it
// hear of the new jobs that fit them (hire_alerts.go).
func (a *App) HireSweep(ctx context.Context) (int, error) {
	n, err := a.hireSweep(ctx)
	if err != nil {
		return n, err
	}
	m, err := a.jobAlertRound(ctx, time.Now(), 3*time.Minute)
	return n + m, err
}

func (a *App) hireSweep(ctx context.Context) (int, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	// jobs that ended
	rows, err := a.DB.Query(ctx, `SELECT id FROM hire_posts WHERE phase='open' AND status IN ('pending', 'published', 'folded') AND expires_at < now() LIMIT 200`)
	if err != nil {
		return n, err
	}
	ended, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return n, err
	}
	for _, id := range ended {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE hire_posts SET phase='expired', closed_at=now() WHERE id=$1 AND phase='open' AND expires_at < now()`, id)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return a.closeApplications(ctx, tx, rules, id)
		})
		if err != nil {
			return n, err
		}
		n++
	}
	// three days before; the mark and the message are kept together, so a
	// message that could not be queued is tried again (review 58fcf7d L47)
	var told int
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE hire_posts SET reminded_at=now() WHERE phase='open' AND status='published' AND reminded_at IS NULL
			AND expires_at < now() + interval '3 days' AND expires_at > now() RETURNING coalesce(branch_id, 0), coalesce(customer_id, 0), title`)
		if err != nil {
			return err
		}
		type due struct {
			branch, person int64
			title          string
		}
		soon, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
			var d due
			return d, r.Scan(&d.branch, &d.person, &d.title)
		})
		if err != nil {
			return err
		}
		for _, d := range soon {
			if d.person != 0 { // a person's job: their messages (§9)
				if err := tell(ctx, tx, d.person, Message{Kind: "jobs", Title: "你的职位 3 天后到期", TitleEn: "Your job ends in 3 days", Body: d.title, BodyEn: d.title,
					Link: "/me/hiring", Key: "jobs.ending", Args: map[string]string{"title": d.title}}); err != nil {
					return err
				}
				continue
			}
			if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: d.branch,
				Text: fmt.Sprintf("你的职位“%s”3 天后到期。还要招人的话，到“员工 → 招聘”点“续期”。", d.title)}); err != nil {
				return err
			}
		}
		told = len(soon)
		return nil
	}); err != nil {
		return n, err
	}
	n += told
	// interviews in the next two hours, the same way
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE hire_applications SET interview = interview || '{"reminded": true}'
			WHERE status='interview' AND interview ? 'at' AND NOT coalesce((interview->>'reminded')::boolean, false)
				AND (interview->>'at')::timestamptz BETWEEN now() AND now() + interval '2 hours' RETURNING id`)
		if err != nil {
			return err
		}
		soonIV, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range soonIV {
			if err := tellApplicant(ctx, tx, id, "interview_soon", "面试快到了", "Your interview is soon"); err != nil {
				return err
			}
		}
		told = len(soonIV)
		return nil
	}); err != nil {
		return n, err
	}
	n += told
	// the morning round-up: between 9 and 11 in the store's time, once a day
	rows, err = a.DB.Query(ctx, `WITH w AS (
			SELECT x.branch_id, count(*) AS n FROM hire_applications x JOIN branches b ON b.id = x.branch_id
			WHERE x.status='new' AND x.created_at < now() - interval '1 day'
				AND extract(hour FROM now() AT TIME ZONE b.timezone) BETWEEN 9 AND 10
				AND NOT EXISTS (SELECT 1 FROM hire_applications y WHERE y.branch_id = x.branch_id AND y.nagged_at > now() - interval '20 hours')
			GROUP BY x.branch_id)
		SELECT branch_id, n FROM w`)
	if err != nil {
		return n, err
	}
	type nag struct {
		branch int64
		n      int
	}
	nags, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (nag, error) {
		var x nag
		return x, r.Scan(&x.branch, &x.n)
	})
	if err != nil {
		return n, err
	}
	for _, x := range nags {
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE hire_applications SET nagged_at=now() WHERE branch_id=$1 AND status='new' AND created_at < now() - interval '1 day'`,
				x.branch); err != nil {
				return err
			}
			return enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: x.branch,
				Text: fmt.Sprintf("有 %d 份投递超过 24 小时还没看。求职者在等回复，到“员工 → 招聘 → 应聘”看看吧。", x.n)})
		}); err != nil {
			return n, err
		}
		n++
	}
	// a person's applications waiting more than a day: once a day in their messages
	rows, err = a.DB.Query(ctx, `SELECT x.poster_id, count(*) FROM hire_applications x
		WHERE x.poster_id IS NOT NULL AND x.status='new' AND x.created_at < now() - interval '1 day'
			AND NOT EXISTS (SELECT 1 FROM hire_applications y WHERE y.poster_id = x.poster_id AND y.nagged_at > now() - interval '20 hours')
		GROUP BY x.poster_id`)
	if err != nil {
		return n, err
	}
	pnags, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (nag, error) {
		var x nag
		return x, r.Scan(&x.branch, &x.n)
	})
	if err != nil {
		return n, err
	}
	for _, x := range pnags {
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE hire_applications SET nagged_at=now() WHERE poster_id=$1 AND status='new' AND created_at < now() - interval '1 day'`,
				x.branch); err != nil {
				return err
			}
			return tell(ctx, tx, x.branch, Message{Kind: "jobs", Title: fmt.Sprintf("有 %d 份投递超过 24 小时还没看", x.n),
				TitleEn: fmt.Sprintf("%d applications have waited more than a day", x.n), Link: "/me/hiring?tab=apps", Key: "jobs.waiting",
				Args: map[string]string{"n": fmt.Sprint(x.n)}})
		}); err != nil {
			return n, err
		}
		n++
	}
	// half a year after a job closed, the store keeps only that someone
	// applied (§10); one the platform took down or that was deleted closed
	// then (review 5b80f72 B25-10: it had no closed_at, and kept the cards)
	tag, err := a.DB.Exec(ctx, `UPDATE hire_applications x SET card='{}', phone='', note='' FROM hire_posts p
		WHERE p.id = x.post_id AND coalesce(p.closed_at, p.gone_at) < now() - interval '180 days' AND x.card <> '{}'`)
	if err != nil {
		return n, err
	}
	n += int(tag.RowsAffected())
	gone, err := a.SweepDeals(ctx)
	if err != nil {
		return n, err
	}
	return n + gone, nil
}

// hireReviewPrompt is what the model is told about a job (§8.3).
const hireReviewPrompt = `You check the job posts restaurants and shops write on a food ordering app, for the people who look for work there. The place of work is always the shop itself. Most posts are fine: a waiter, a cook, a rider, the pay, the hours, meals and a room offered.

Say whether the job (and its pictures, if any) breaks one of these rules:
1. discrimination: asking for an age, a sex, looks, height, marriage or children, a people, a birthplace or a religion (asking for a language is allowed); or illegal work
2. harassment or insults
3. a scam: the applicant pays anything (a deposit, training, a uniform, a medical check, a placement fee), work in another city or country, flights or visas arranged, contacts off the platform (phone numbers, WeChat, WhatsApp, links), pay far too good to be true, a job that is not at this shop
5. spam: the same job again and again, or text that means nothing

Answer "pass" when it breaks no rule, "suspect" when a person should look at it, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass) and one short reason in Simplified Chinese.`
