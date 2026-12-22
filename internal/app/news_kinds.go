package app

import (
	"context"
	"net/http"
	"time"
)

// The kinds of a news beyond the editors' own reports and briefs (docs/
// NEWS_DESIGN.md §4.1, the second batch): a licensed copy of a source's
// whole text, under a licence on record, and a link, a title and one
// sentence that open the original.

// newsChecksOf are the lines of the checklist an editor ticks for a kind
// (§6.3): the pictures' sources and the likeness are checked here.
func newsChecksOf(kind string) []string {
	switch kind {
	case "repost":
		return []string{"sources", "no_names"}
	case "link":
		return []string{"sources"}
	}
	// the facts are checked one by one in the text (docs/NEWS_DESK_DESIGN.md
	// §6.2), not with one box
	return []string{"sources", "no_names"}
}

// newsLic is a licence as a licensed copy needs it.
type newsLic struct {
	ID         int64
	SourceID   int64
	SourceName string
	SourceURL  string
	SourceLang string
	Scope      string
	StartsOn   time.Time
	EndsOn     *time.Time
	MayRetitle bool
	MayIndex   bool
}

// usable: a licence of the whole text, begun and not ended (its last day counts).
func (l *newsLic) usable(now time.Time) bool {
	if l == nil || l.Scope != "full" {
		return false
	}
	day := now.UTC().Truncate(24 * time.Hour)
	return !l.StartsOn.After(day) && (l.EndsOn == nil || !l.EndsOn.Before(day))
}

func newsLicOf(ctx context.Context, q Querier, id int64) (*newsLic, error) {
	if id == 0 {
		return nil, nil
	}
	l := &newsLic{}
	err := q.QueryRow(ctx, `SELECT l.id, l.source_id, s.name, s.url, s.lang, l.scope, l.starts_on, l.ends_on, l.may_retitle, l.may_index
		FROM news_licenses l JOIN news_sources s ON s.id = l.source_id WHERE l.id=$1`, id).
		Scan(&l.ID, &l.SourceID, &l.SourceName, &l.SourceURL, &l.SourceLang, &l.Scope, &l.StartsOn, &l.EndsOn, &l.MayRetitle, &l.MayIndex)
	if isNoRows(err) {
		return nil, nil
	}
	return l, err
}

var errNewsLicense = Err(http.StatusUnprocessableEntity, "NEWS_LICENSE", "a licensed copy needs a licence of the whole text, in force")

// cleanNewsKind keeps to each kind what it is made of: a link has no text,
// no picture of its own and no comments; a licensed copy names its licence's
// source and only it; a news is in a topic that is there.
func (a *App) cleanNewsKind(ctx context.Context, q Querier, in *NewsIn) error {
	in.LinkURL = oneLine(in.LinkURL)
	facts := []NewsFact{}
	for _, f := range in.Facts {
		if f.X = oneLine(f.X); f.X != "" {
			if runes(f.X) > 80 {
				return ErrValidation("a fact to check is at most 80 characters")
			}
			facts = append(facts, f)
		}
	}
	in.Facts = facts
	if in.TopicID != 0 {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM news_topics WHERE id=$1)`, in.TopicID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("no such topic")
		}
	}
	switch in.Kind {
	case "link":
		if in.LinkURL != "" {
			u, ok := cleanWebURL(in.LinkURL)
			if !ok || u == "" {
				return ErrValidation("the link is not an address of the web")
			}
			in.LinkURL = u
		}
		in.Body, in.Impact, in.Cover, in.Facts = []NewsBlock{}, []string{}, nil, []NewsFact{}
		in.CommentMode, in.LicenseID = "off", 0
		// the one source is the original's
		if len(in.Sources) > 1 {
			in.Sources = in.Sources[:1]
		}
		if len(in.Sources) == 1 && in.Sources[0].URL == "" {
			in.Sources[0].URL = in.LinkURL
		}
	case "repost":
		in.LinkURL = ""
		lic, err := newsLicOf(ctx, q, in.LicenseID)
		if err != nil {
			return err
		}
		if in.LicenseID != 0 && lic == nil {
			return ErrValidation("no such licence")
		}
		if lic != nil {
			// the copy names the licensed source, with the original's address if given
			src := NewsSourceRef{SourceID: lic.SourceID, Name: lic.SourceName, URL: lic.SourceURL, Lang: lic.SourceLang, Use: "ref"}
			for _, s := range in.Sources {
				if s.SourceID == lic.SourceID && s.URL != "" {
					src.URL, src.Title = s.URL, s.Title
				}
			}
			in.Sources = []NewsSourceRef{src}
		}
	default:
		in.LinkURL, in.LicenseID = "", 0
	}
	return nil
}
