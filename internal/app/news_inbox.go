package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 采集箱 (docs/NEWS_DESIGN.md §6.4, 效果图 09 左): the leads, each an event
// with the sources that told it; an editor writes one up, sets it as a
// link, ignores it or puts it into another.

// NewsLeadItem is what a source said of a lead.
type NewsLeadItem struct {
	ID        int64      `json:"id"`
	SourceID  int64      `json:"source_id"`
	Source    string     `json:"source"`
	Trust     string     `json:"trust"`
	URL       string     `json:"url"`
	Title     string     `json:"title"`
	Summary   string     `json:"summary,omitempty"`
	Lang      string     `json:"lang,omitempty"`
	Published *time.Time `json:"published_at,omitempty"`
	// Ops: pushed through the platform's operations API by this key
	// (docs/OPS_API_DESIGN.md YY71): the inbox says "接口"
	Ops string `json:"ops,omitempty"`
}

// NewsLead is a lead of the inbox.
type NewsLead struct {
	ID         int64          `json:"id"`
	Title      string         `json:"title"`
	Note       string         `json:"note,omitempty"`
	SectionID  int64          `json:"section_id"`
	Section    string         `json:"section,omitempty"`
	Country    string         `json:"country,omitempty"`
	PlazaID    int64          `json:"plaza_id"`
	City       string         `json:"city,omitempty"`
	Weight     string         `json:"weight"`
	Status     string         `json:"status"`
	MergedInto int64          `json:"merged_into,omitempty"`
	ArticleID  int64          `json:"article_id,omitempty"`
	FirstAt    time.Time      `json:"first_at"`
	Read       bool           `json:"ai_read"`
	Items      []NewsLeadItem `json:"items"`
}

// NewsInboxFilter picks the leads.
type NewsInboxFilter struct {
	Status    string
	SectionID int64
	Country   string
	Weight    string
	Q         string
	Page      int
}

// NewsInboxPage is a page of the inbox and its counts.
type NewsInboxPage struct {
	Items  []NewsLead     `json:"items"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
	AI     bool           `json:"ai"`
}

const newsInboxSize = 30

// NewsInbox lists the leads, the newest first: by default those not handled.
func (a *App) NewsInbox(ctx context.Context, f NewsInboxFilter) (*NewsInboxPage, error) {
	if f.Status == "" {
		f.Status = "new"
	}
	if !slices.Contains([]string{"new", "written", "ignored", "all"}, f.Status) {
		return nil, ErrValidation("unknown status")
	}
	if f.Page < 1 {
		f.Page = 1
	}
	where := []string{"l.status <> 'merged'"}
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.Status != "all" {
		where = append(where, "l.status = "+arg(f.Status))
	}
	if f.SectionID != 0 {
		where = append(where, "l.section_id = "+arg(f.SectionID))
	}
	if f.Country != "" {
		where = append(where, "l.country = "+arg(strings.ToUpper(f.Country)))
	}
	if f.Weight != "" {
		where = append(where, "l.weight = "+arg(f.Weight))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		p := arg(like(SearchText(q, 50)))
		where = append(where, "(l.title ILIKE "+p+" OR EXISTS (SELECT 1 FROM news_feed_items i WHERE i.lead_id = l.id AND i.title ILIKE "+p+"))")
	}
	w := strings.Join(where, " AND ")
	out := &NewsInboxPage{Items: []NewsLead{}, Counts: map[string]int{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM news_leads l WHERE `+w, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	args = append(args, newsInboxSize, (f.Page-1)*newsInboxSize)
	rows, err := a.DB.Query(ctx, `SELECT l.id, l.title, l.note, coalesce(l.section_id, 0), coalesce(s.name, ''), l.country, coalesce(l.plaza_id, 0),
			coalesce(p.name, ''), l.weight, l.status, coalesce(l.merged_into, 0), coalesce(l.article_id, 0), l.first_at, l.ai_at IS NOT NULL
		FROM news_leads l LEFT JOIN news_sections s ON s.id = l.section_id LEFT JOIN plazas p ON p.id = l.plaza_id
		WHERE `+w+fmt.Sprintf(` ORDER BY (l.status = 'new' AND l.weight = 'urgent') DESC, l.first_at DESC, l.id DESC LIMIT $%d OFFSET $%d`,
		len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	out.Items, err = pgx.CollectRows(rows, scanNewsLead)
	if err != nil {
		return nil, err
	}
	if err := a.fillLeadItems(ctx, out.Items); err != nil {
		return nil, err
	}
	var nNew, nUrgent, nWritten, nIgnored int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'new'), count(*) FILTER (WHERE status = 'new' AND weight = 'urgent'),
			count(*) FILTER (WHERE status = 'written'), count(*) FILTER (WHERE status = 'ignored') FROM news_leads`).
		Scan(&nNew, &nUrgent, &nWritten, &nIgnored); err != nil {
		return nil, err
	}
	out.Counts["new"], out.Counts["urgent"], out.Counts["written"], out.Counts["ignored"] = nNew, nUrgent, nWritten, nIgnored
	m, err := a.newsAIModel(ctx, false)
	out.AI = m != ""
	return out, err
}

func scanNewsLead(r pgx.CollectableRow) (NewsLead, error) {
	var l NewsLead
	err := r.Scan(&l.ID, &l.Title, &l.Note, &l.SectionID, &l.Section, &l.Country, &l.PlazaID, &l.City, &l.Weight, &l.Status, &l.MergedInto,
		&l.ArticleID, &l.FirstAt, &l.Read)
	l.Items = []NewsLeadItem{}
	return l, err
}

// fillLeadItems reads what the sources said of the leads.
func (a *App) fillLeadItems(ctx context.Context, leads []NewsLead) error {
	if len(leads) == 0 {
		return nil
	}
	ids := make([]int64, len(leads))
	at := map[int64]int{}
	for i, l := range leads {
		ids[i], at[l.ID] = l.ID, i
	}
	rows, err := a.DB.Query(ctx, `SELECT i.lead_id, i.id, i.source_id, s.name, s.trust, i.url, i.title, i.summary, i.lang, i.published_at, coalesce(k.name, '')
		FROM news_feed_items i JOIN news_sources s ON s.id = i.source_id LEFT JOIN ops_keys k ON k.id = i.ops_key_id
		WHERE i.lead_id = ANY($1) ORDER BY i.lead_id, coalesce(i.published_at, i.fetched_at), i.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var lead int64
		var it NewsLeadItem
		if err := rows.Scan(&lead, &it.ID, &it.SourceID, &it.Source, &it.Trust, &it.URL, &it.Title, &it.Summary, &it.Lang, &it.Published, &it.Ops); err != nil {
			return err
		}
		if i, ok := at[lead]; ok && len(leads[i].Items) < 20 {
			leads[i].Items = append(leads[i].Items, it)
		}
	}
	return rows.Err()
}

func (a *App) newsLead(ctx context.Context, q Querier, id int64, lock bool) (*NewsLead, error) {
	sql := `SELECT l.id, l.title, l.note, coalesce(l.section_id, 0), coalesce(s.name, ''), l.country, coalesce(l.plaza_id, 0),
			coalesce(p.name, ''), l.weight, l.status, coalesce(l.merged_into, 0), coalesce(l.article_id, 0), l.first_at, l.ai_at IS NOT NULL
		FROM news_leads l LEFT JOIN news_sections s ON s.id = l.section_id LEFT JOIN plazas p ON p.id = l.plaza_id WHERE l.id = $1`
	if lock {
		sql += ` FOR UPDATE OF l`
	}
	rows, err := q.Query(ctx, sql, id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanNewsLead)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errNewsLeadNotFound
	}
	if err := a.fillLeadItems(ctx, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

var errNewsLeadNotFound = Err(http.StatusNotFound, "LEAD_NOT_FOUND", "no such lead")

// newsLeadDraft is the news a lead starts: its sources named, what they
// said in the notes for the editor and the model (never shown).
func newsLeadDraft(l *NewsLead, secs []NewsSection) NewsIn {
	in := NewsIn{Kind: "report", Lang: "zh", Title: firstRunes(l.Title, newsTitleMax), SectionID: l.SectionID, Country: l.Country,
		PlazaID: l.PlazaID, Scope: "country", Weight: "normal", Checks: map[string]bool{}}
	if l.Weight == "important" || l.Weight == "urgent" {
		in.Weight = "important"
	}
	if l.PlazaID != 0 {
		in.Scope = "city"
	} else if l.Country == "" {
		in.Scope = "global"
	}
	if in.SectionID == 0 && len(secs) > 0 {
		in.SectionID = secs[0].ID
	}
	var refs strings.Builder
	seen := map[int64]bool{}
	for _, it := range l.Items {
		fmt.Fprintf(&refs, "%s：%s\n%s\n", it.Source, it.Title, it.URL)
		if it.Summary != "" {
			refs.WriteString(it.Summary + "\n")
		}
		refs.WriteString("\n")
		if seen[it.SourceID] || len(in.Sources) >= newsSourcesMax {
			continue
		}
		seen[it.SourceID] = true
		in.Sources = append(in.Sources, NewsSourceRef{SourceID: it.SourceID, Name: it.Source, URL: it.URL, Title: firstRunes(it.Title, 200),
			Lang: it.Lang, Use: "ref"})
	}
	in.Refs = firstRunes(refs.String(), newsRefsMax)
	return in
}

// WriteNewsLead starts a news from a lead ("写成新闻"): a draft with its
// sources and their summaries; asked again, the same draft.
func (a *App) WriteNewsLead(ctx context.Context, d NewsDesk, id int64) (int64, error) {
	secs, err := a.NewsSections(ctx, false)
	if err != nil {
		return 0, err
	}
	var article int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		l, err := a.newsLead(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if l.Status == "merged" {
			return Err(http.StatusConflict, "LEAD_MERGED", "this lead was put into another")
		}
		if l.ArticleID != 0 {
			var status string
			err := tx.QueryRow(ctx, `SELECT status FROM news_articles WHERE id=$1`, l.ArticleID).Scan(&status)
			if err == nil && status != "removed" {
				article = l.ArticleID
				return nil
			}
			if err != nil && !isNoRows(err) {
				return err
			}
		}
		in := newsLeadDraft(l, secs)
		if article, err = a.saveNewsTx(ctx, tx, d, 0, in); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET lead_id=$2 WHERE id=$1`, article, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE news_leads SET status='written', article_id=$2, handled_by=$3, updated_at=now() WHERE id=$1`, id, article, d.UserID)
		return err
	})
	return article, err
}

// NewsLinkIn sets a lead as a link (§4.1): one source's original, a title
// and one sentence.
type NewsLinkIn struct {
	ItemID    int64  `json:"item_id"`
	Title     string `json:"title"`
	Dek       string `json:"dek"`
	SectionID int64  `json:"section_id"`
	Scope     string `json:"scope"`
	Country   string `json:"country"`
	PlazaID   int64  `json:"plaza_id"`
}

// LinkNewsLead sends a lead out as a link at once ("设成外链"); one that
// needs a second editor waits for them. It answers the news and its state.
func (a *App) LinkNewsLead(ctx context.Context, d NewsDesk, id int64, in NewsLinkIn) (int64, string, error) {
	var article int64
	var status string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		l, err := a.newsLead(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if l.Status != "new" && l.Status != "ignored" {
			return Err(http.StatusConflict, "LEAD_HANDLED", "this lead was written up or put into another")
		}
		var it *NewsLeadItem
		for i := range l.Items {
			if l.Items[i].ID == in.ItemID || in.ItemID == 0 && it == nil {
				it = &l.Items[i]
			}
		}
		if it == nil {
			return ErrValidation("pick one of the lead's sources")
		}
		if in.Scope == "" {
			in.Scope, in.Country, in.PlazaID = "country", l.Country, l.PlazaID
			if l.PlazaID != 0 {
				in.Scope = "city"
			} else if l.Country == "" {
				in.Scope = "global"
			}
		}
		if in.SectionID == 0 {
			in.SectionID = l.SectionID
		}
		n := NewsIn{Kind: "link", Lang: "zh", Title: in.Title, Dek: in.Dek, SectionID: in.SectionID, Scope: in.Scope, Country: in.Country,
			PlazaID: in.PlazaID, LinkURL: it.URL, Checks: map[string]bool{"sources": true},
			Sources: []NewsSourceRef{{SourceID: it.SourceID, Name: it.Source, URL: it.URL, Title: firstRunes(it.Title, 200), Lang: it.Lang, Use: "ref"}}}
		if article, err = a.saveNewsTx(ctx, tx, d, 0, n); err != nil {
			return err
		}
		row, _, review, err := a.newsReadyTx(ctx, tx, article)
		if err != nil {
			return err
		}
		if review {
			status = "review"
			// sent as any other: counted, kept and noted, so that the next time
			// is its second (review d70f746 B25…-22)
			if err := submitNewsTx(ctx, tx, row, d.UserID); err != nil {
				return err
			}
		} else if status, err = a.goOut(ctx, tx, row, 0); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_articles SET lead_id=$2 WHERE id=$1`, article, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE news_leads SET status='written', article_id=$2, handled_by=$3, updated_at=now() WHERE id=$1`,
			id, article, d.UserID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, d.actor(), "news.link", "news_article", article, map[string]any{"lead": id, "status": status})
	})
	return article, status, err
}

// SetNewsLead ignores a lead, takes it back, or puts it into another.
func (a *App) SetNewsLead(ctx context.Context, d NewsDesk, id int64, what string, into int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		l, err := a.newsLead(ctx, tx, id, true)
		if err != nil {
			return err
		}
		switch what {
		case "ignore":
			if l.Status != "new" {
				return errNewsState
			}
			_, err = tx.Exec(ctx, `UPDATE news_leads SET status='ignored', handled_by=$2, updated_at=now() WHERE id=$1`, id, d.UserID)
		case "reopen":
			if l.Status != "ignored" {
				return errNewsState
			}
			_, err = tx.Exec(ctx, `UPDATE news_leads SET status='new', handled_by=NULL, updated_at=now() WHERE id=$1`, id)
		case "merge":
			if l.Status == "merged" || l.Status == "written" {
				return errNewsState
			}
			t, err := a.newsLead(ctx, tx, into, true)
			if err != nil {
				return err
			}
			if t.ID == id || t.Status == "merged" {
				return ErrValidation("put it into another lead that is not merged")
			}
			return a.mergeLead(ctx, tx, id, into, d.UserID)
		default:
			return ErrValidation("unknown action")
		}
		return err
	})
}

// newsLeadCleanup goes with the daily clean-up: the leads and items of a
// month ago (§6.4); a news written from one keeps only its sources.
var newsLeadCleanup = []string{
	fmt.Sprintf(`DELETE FROM news_feed_items WHERE fetched_at < now() - interval '%d days'`, newsLeadDays),
	fmt.Sprintf(`DELETE FROM news_leads l WHERE l.first_at < now() - interval '%d days' AND l.updated_at < now() - interval '%d days'
		AND NOT EXISTS (SELECT 1 FROM news_feed_items i WHERE i.lead_id = l.id)`, newsLeadDays, newsLeadDays),
}
