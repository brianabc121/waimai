package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// 先问一句 (docs/JOBS_RESEARCH_DESIGN.md §3): one who has not applied to a
// job may ask it three ready questions, each once. It is a conversation like
// an application's, its row 'asking': the poster gets the question and the
// name they go by here, no card and no phone; they write on only once the
// poster has answered, so that nobody floods who hires. Applying turns the
// row into an application, in the same conversation.

// jobAsks are the questions: still hiring, when could I start, is there
// housing. What each says: sys.jobs.ask.*; the pages say it in the reader's
// language by which it is (data.ask).
var jobAsks = []string{"open", "start", "live"}

var (
	errAsked     = Err(http.StatusConflict, "ASKED", "you asked this already")
	errAskWait   = Err(http.StatusConflict, "ASK_WAIT", "they have not answered yet: ask one of the questions, or apply")
	errOnlyAsked = Err(http.StatusConflict, "ONLY_ASKED", "they only asked, and have not applied")
)

// JobAsked is what one asked of a job without applying: the questions, and
// whether the poster has answered.
type JobAsked struct {
	ID       int64    `json:"id"`
	Thread   int64    `json:"thread_id"`
	Qs       []string `json:"qs"`
	Answered bool     `json:"answered"`
}

// jobAskedOf reads what was asked in an 'asking' row.
func jobAskedOf(ctx context.Context, q Querier, id int64) (*JobAsked, error) {
	out := &JobAsked{ID: id, Qs: []string{}}
	// (asked since the row began: one taken back before is another time)
	err := q.QueryRow(ctx, `SELECT coalesce(t.id, 0), x.answered_at IS NOT NULL,
			coalesce((SELECT array_agg(m.data->>'ask' ORDER BY m.id) FROM deal_messages m
				WHERE m.thread_id = t.id AND m.sender = 'customer' AND m.data ? 'ask' AND m.sent_at >= x.created_at), '{}')
		FROM hire_applications x LEFT JOIN deal_threads t ON t.application_id = x.id WHERE x.id=$1`, id).Scan(&out.Thread, &out.Answered, &out.Qs)
	return out, err
}

// hiringJob is a job that takes applications and questions now.
type hiringJob struct {
	branchID, posterID int64
	permit, title      string
	country            ChannelCountry
}

// hiringNow locks a job somebody writes to: out and open, its poster still
// hiring, in a country with the channel on, and not their own.
func (a *App) hiringNow(ctx context.Context, tx pgx.Tx, customerID, jobID int64) (*hiringJob, error) {
	j := &hiringJob{}
	var status, phase, country string
	var expires time.Time
	var off *time.Time
	var gone bool
	err := tx.QueryRow(ctx, `SELECT coalesce(j.branch_id, 0), coalesce(j.customer_id, 0), j.status, j.phase, j.permit, j.title, j.expires_at,
			CASE WHEN j.poster = 'person' THEN j.country_code ELSE coalesce(b.country_code, '') END,
			CASE WHEN j.poster = 'person' THEN pc.hire_off_until ELSE b.hire_off_until END,
			-- a store gone or a merchant stopped hires no more, as the lists say (review 5b80f72 B25-6)
			CASE WHEN j.poster = 'person' THEN pc.closed_at IS NOT NULL
				ELSE b.deleted_at IS NOT NULL OR m.deleted_at IS NOT NULL OR m.status IS DISTINCT FROM 'active' END
		FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id LEFT JOIN merchants m ON m.id = b.merchant_id
			LEFT JOIN customers pc ON pc.id = j.customer_id
		WHERE j.id=$1 FOR UPDATE OF j`, jobID).
		Scan(&j.branchID, &j.posterID, &status, &phase, &j.permit, &j.title, &expires, &country, &off, &gone)
	if isNoRows(err) {
		return nil, errJobNotFound
	}
	if err != nil {
		return nil, err
	}
	if status != "published" || phase != "open" || expires.Before(time.Now()) || off != nil && off.After(time.Now()) || gone {
		return nil, Err(http.StatusConflict, "JOB_CLOSED", "the job is not hiring any more")
	}
	if j.posterID == customerID {
		return nil, Err(http.StatusConflict, "OWN_JOB", "this is your own job")
	}
	if j.country, err = a.channelCountry(ctx, country); err != nil {
		return nil, err
	}
	if !j.country.JobsOn {
		return nil, errJobsOff
	}
	return j, nil
}

// applyPace is how many jobs a day one may write to (§9), the questions with
// the applications; a job asked already and applied to now is one. It
// answers with their phone number.
func applyPace(ctx context.Context, tx pgx.Tx, rules ChannelRules, customerID, jobID int64) (phone string, err error) {
	var today int
	var joined time.Time
	var struck *time.Time
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM hire_applications WHERE customer_id=$1 AND created_at > now() - interval '1 day'
				AND NOT (post_id=$2 AND status='asking')),
			c.created_at, p.struck_at, c.phone
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, customerID, jobID).Scan(&today, &joined, &struck, &phone); err != nil {
		return "", err
	}
	limit := rules.AppliesNormal
	switch {
	case struck != nil && time.Since(*struck) < 30*24*time.Hour:
		limit = rules.AppliesLimited
	case time.Since(joined) < 7*24*time.Hour:
		limit = rules.AppliesNew
	}
	if today >= limit {
		return "", errDailyLimit("applications", limit)
	}
	return phone, nil
}

// applicationBlocked: the poster blocked the conversation this customer had
// about the job. Writing anew would open it again (review 5b80f72 B25-2).
func applicationBlocked(ctx context.Context, tx pgx.Tx, customerID, jobID int64) error {
	var blocked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM deal_threads t JOIN hire_applications h ON h.id = t.application_id
			WHERE h.post_id=$1 AND h.customer_id=$2 AND t.other_blocked_at IS NOT NULL)`, jobID, customerID).Scan(&blocked); err != nil {
		return err
	}
	if blocked {
		return errDealBlocked
	}
	return nil
}

// AskJob asks a job one of the ready questions.
func (a *App) AskJob(ctx context.Context, customerID, jobID int64, q, idemKey string) (*Applied, error) {
	if !slices.Contains(jobAsks, q) {
		return nil, ErrValidation("open, start or live")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &Applied{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("ask:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(map[string]any{"job": jobID, "q": q}), out); err != nil || replayed {
			return err
		}
		job, err := a.hiringNow(ctx, tx, customerID, jobID)
		if err != nil {
			return err
		}
		var was string
		var tookBack bool
		err = tx.QueryRow(ctx, `SELECT id, status, withdrawn_at IS NOT NULL FROM hire_applications WHERE post_id=$1 AND customer_id=$2 FOR UPDATE`,
			jobID, customerID).Scan(&out.ID, &was, &tookBack)
		if err != nil && !isNoRows(err) {
			return err
		}
		first := was != "asking"
		// the name they go by here; the card is sent by applying
		var name, lang string
		if err := tx.QueryRow(ctx, `SELECT nickname, lang FROM customers WHERE id=$1`, customerID).Scan(&name, &lang); err != nil {
			return err
		}
		card := cardCopy(&SeekerCard{Name: name, Wants: []string{}, Kinds: []string{}, Days: []int{}, Parts: []string{}, Langs: []JobLang{}, Experience: []SeekerExp{}})
		switch {
		case was == "":
			if _, err := applyPace(ctx, tx, rules, customerID, jobID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO hire_applications (post_id, branch_id, poster_id, customer_id, card, status)
				VALUES ($1,nullif($2, 0),nullif($3, 0),$4,$5,'asking') RETURNING id`, jobID, job.branchID, job.posterID, customerID, card).Scan(&out.ID); err != nil {
				return err
			}
		case was == "asking":
			if err := applicationBlocked(ctx, tx, customerID, jobID); err != nil {
				return err
			}
			asked, err := jobAskedOf(ctx, tx, out.ID)
			if err != nil {
				return err
			}
			if slices.Contains(asked.Qs, q) {
				return errAsked
			}
		case was == "withdrawn" || was == "closed" && tookBack:
			// taken back before: it begins anew, as applying again does
			if err := applicationBlocked(ctx, tx, customerID, jobID); err != nil {
				return err
			}
			if _, err := applyPace(ctx, tx, rules, customerID, jobID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE hire_applications SET card=$2, phone='', permit_ok=false, note='', status='asking', reject_reason='', interview=NULL,
					interview_sealed=NULL, created_at=now(), seen_at=NULL, answered_at=NULL, updated_at=now(), nagged_at=NULL, withdrawn_at=NULL WHERE id=$1`, out.ID, card); err != nil {
				return err
			}
		default:
			return errApplied
		}
		if out.ThreadID, err = openDealThread(ctx, tx, out.ID, customerID, Poster{BranchID: job.branchID, CustomerID: job.posterID}, rules.DealKeepDays); err != nil {
			return err
		}
		t, err := loadDealThread(ctx, tx, out.ThreadID, true)
		if err != nil {
			return err
		}
		if t.CustBlocked {
			return Err(http.StatusConflict, "DEAL_YOU_BLOCKED", "you blocked this conversation: unblock it to write")
		}
		if first && job.posterID != 0 {
			// a person's job: the line on top of the conversation (§7.4)
			if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", ForSide: "customer",
				Data: map[string]any{"event": "person_job"}}); err != nil {
				return err
			}
		}
		if !IsLang(lang) {
			lang = "en"
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "customer", Kind: "text", Body: a.sysTextIn(ctx, tx, lang, "sys.jobs.ask."+q), Lang: lang,
			Data: map[string]any{"ask": q}}); err != nil {
			return err
		}
		if err := a.dealAlert(ctx, tx, t, "customer"); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// askMayWrite: in a conversation that is only a question, its customer
// writes words of their own once the poster has answered.
func askMayWrite(ctx context.Context, tx pgx.Tx, applicationID int64) error {
	var wait bool
	if err := tx.QueryRow(ctx, `SELECT status='asking' AND answered_at IS NULL FROM hire_applications WHERE id=$1`, applicationID).Scan(&wait); err != nil {
		return err
	}
	if wait {
		return errAskWait
	}
	return nil
}

// closeAsks closes the conversations of those who only asked, when the job
// closes: they are told in it, not in their messages.
func (a *App) closeAsks(ctx context.Context, tx pgx.Tx, rules ChannelRules, jobID int64) error {
	rows, err := tx.Query(ctx, `SELECT t.id, x.id FROM hire_applications x JOIN deal_threads t ON t.application_id = x.id
		WHERE x.post_id=$1 AND x.status='asking' AND t.closes_at IS NULL`, jobID)
	if err != nil {
		return err
	}
	type ask struct{ thread, id int64 }
	asks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x ask, err error) { return x, r.Scan(&x.thread, &x.id) })
	if err != nil {
		return err
	}
	for _, x := range asks {
		if err := closeDeal(ctx, tx, x.id, rules.DealCloseDays); err != nil {
			return err
		}
		t, err := loadDealThread(ctx, tx, x.thread, true)
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", Data: map[string]any{"event": "closed"}}); err != nil {
			return err
		}
	}
	return nil
}
