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

// A new set of models tried on a few stores first
// (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.3, Q31): the stores chosen answer
// with it, every other store keeps the set in use. The page compares the two
// sides since it began; adopting it saves it as the newest version for
// everyone, stopping it puts the stores back. One trial at a time, and the
// platform's support is never in one.

const assistTrialMaxStores = 20

// AssistModelTrial is the trial running now, or the last one.
type AssistModelTrial struct {
	ID             int64             `json:"id"`
	Config         AssistModels      `json:"config"`
	Note           string            `json:"note"`
	Stores         []AssistTrialShop `json:"stores"`
	BaseVersion    int64             `json:"base_version"`
	Status         string            `json:"status"` // running, adopted, stopped
	AdoptedVersion *int64            `json:"adopted_version"`
	By             string            `json:"by"`
	At             time.Time         `json:"at"`
	EndedBy        string            `json:"ended_by"`
	EndedAt        *time.Time        `json:"ended_at"`
	// Sides compares the stores on trial with all the others since it began.
	Sides []AssistTrialSide `json:"sides"`
}

// AssistTrialShop is a store on trial.
type AssistTrialShop struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Merchant string `json:"merchant"`
}

// AssistTrialSide is one side of the comparison: the stores on trial, or
// the others.
type AssistTrialSide struct {
	Side    string  `json:"side"` // trial, others
	Stores  int     `json:"stores"`
	Cases   int     `json:"cases"`
	Direct  int     `json:"direct"` // answered by the assistant, no one handed it
	Bad     int     `json:"bad"`    // rated "not right"
	CostUSD float64 `json:"cost_usd"`
	PerCase float64 `json:"per_case_usd"`
}

// assistModelsFor is the set a store answers with: the trial's when it is
// on one, else the one in use. trial is the trial's id, or 0.
func (a *App) assistModelsFor(ctx context.Context, q Querier, branchID int64) (m AssistModels, ver int64, trial int64, err error) {
	if branchID != 0 {
		var raw []byte
		err := q.QueryRow(ctx, `SELECT id, config FROM assist_model_trials WHERE status='running' AND $1 = ANY(branch_ids)`, branchID).Scan(&trial, &raw)
		if err == nil {
			m = defaultAssistModels("")
			if json.Unmarshal(raw, &m) == nil {
				if m, err = m.clean(); err == nil {
					return m, 0, trial, nil
				}
			}
		} else if !isNoRows(err) {
			return AssistModels{}, 0, 0, err
		}
	}
	m, ver, err = a.assistModelsNow(ctx, q)
	return m, ver, 0, err
}

// AdminModelTrial is the trial running now, or the last one (nil: none yet).
func (a *App) AdminModelTrial(ctx context.Context) (*AssistModelTrial, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM assist_model_trials ORDER BY (status='running') DESC, id DESC LIMIT 1`).Scan(&id)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a.modelTrial(ctx, id)
}

func (a *App) modelTrial(ctx context.Context, id int64) (*AssistModelTrial, error) {
	t := &AssistModelTrial{Stores: []AssistTrialShop{}, Sides: []AssistTrialSide{}}
	var raw []byte
	var ids []int64
	err := a.DB.QueryRow(ctx, `SELECT t.id, t.config, t.note, t.branch_ids, t.base_version, t.status, t.adopted_version,
			COALESCE(NULLIF(u.display_name,''), u.username, ''), t.created_at, COALESCE(NULLIF(e.display_name,''), e.username, ''), t.ended_at
		FROM assist_model_trials t LEFT JOIN users u ON u.id=t.created_by LEFT JOIN users e ON e.id=t.ended_by WHERE t.id=$1`, id).
		Scan(&t.ID, &raw, &t.Note, &ids, &t.BaseVersion, &t.Status, &t.AdoptedVersion, &t.By, &t.At, &t.EndedBy, &t.EndedAt)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Config = defaultAssistModels("")
	_ = json.Unmarshal(raw, &t.Config)
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, m.name FROM branches b JOIN merchants m ON m.id=b.merchant_id
		WHERE b.id = ANY($1) ORDER BY b.id`, ids)
	if err != nil {
		return nil, err
	}
	if t.Stores, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistTrialShop, error) {
		var s AssistTrialShop
		return s, r.Scan(&s.ID, &s.Name, &s.Merchant)
	}); err != nil {
		return nil, err
	}
	to := time.Now()
	if t.EndedAt != nil {
		to = *t.EndedAt
	}
	// the two sides over the same time: the stores' inquiries and what they
	// cost, with that of the calls no longer listed (foldAICalls)
	rows, err = a.DB.Query(ctx, `WITH c AS (
			SELECT branch_id = ANY($1) AS trial, count(*) AS cases, count(DISTINCT branch_id) AS stores,
				count(*) FILTER (WHERE handoff_reason='' AND status IN ('answered','done')) AS direct, count(*) FILTER (WHERE rating='bad') AS bad
			FROM assist_cases WHERE kind='store' AND started_at >= $2 AND started_at < $3 GROUP BY 1),
		k AS (SELECT branch_id = ANY($1) AS trial, COALESCE(sum(cost_usd), 0)::float8 AS cost FROM ai_calls
			WHERE feature='chat_assistant' AND branch_id IS NOT NULL AND created_at >= $2 AND created_at < $3 GROUP BY 1)
		SELECT s.trial, COALESCE(c.stores, 0), COALESCE(c.cases, 0), COALESCE(c.direct, 0), COALESCE(c.bad, 0),
			COALESCE(k.cost, 0) + (SELECT CASE WHEN s.trial THEN old_cost_trial ELSE old_cost_others END FROM assist_model_trials WHERE id=$4)::float8
		FROM (VALUES (true), (false)) s(trial) LEFT JOIN c ON c.trial = s.trial LEFT JOIN k ON k.trial = s.trial ORDER BY s.trial DESC`,
		ids, t.At, to, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s AssistTrialSide
		var trial bool
		if err := rows.Scan(&trial, &s.Stores, &s.Cases, &s.Direct, &s.Bad, &s.CostUSD); err != nil {
			return nil, err
		}
		s.Side = "others"
		if trial {
			s.Side = "trial"
		}
		if s.Cases > 0 {
			s.PerCase = s.CostUSD / float64(s.Cases)
		}
		t.Sides = append(t.Sides, s)
	}
	return t, rows.Err()
}

// AssistTrialIn starts a trial.
type AssistTrialIn struct {
	Config   AssistModels `json:"config"`
	Note     string       `json:"note"`
	Branches []int64      `json:"branch_ids"`
}

// AdminStartModelTrial tries a set of models on a few stores.
func (a *App) AdminStartModelTrial(ctx context.Context, actor AdminActor, in AssistTrialIn) (*AssistModelTrial, error) {
	m, err := in.Config.clean()
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, id := range in.Branches {
		if id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > assistTrialMaxStores {
		return nil, ErrValidation(fmt.Sprintf("choose 1 to %d stores", assistTrialMaxStores))
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM branches WHERE id = ANY($1)`, ids).Scan(&n); err != nil {
		return nil, err
	}
	if n != len(ids) {
		return nil, ErrNotFound
	}
	_, ver, err := a.assistModelsNow(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO assist_model_trials (config, note, branch_ids, base_version, status, created_by)
			VALUES ($1,$2,$3,$4,'running',$5) RETURNING id`, jsonOf(m), cutText(strings.TrimSpace(in.Note), 300), ids, ver, nullID(actor.ID)).Scan(&id)
		if isUnique(err, "assist_model_trials_running") {
			return Err(http.StatusConflict, "ASSIST_TRIAL_RUNNING", "a trial is running: adopt it or stop it first")
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "assistant.models_trial", "assistant", id, map[string]any{"stores": ids, "config": m, "base": ver})
	})
	if err != nil {
		return nil, err
	}
	return a.modelTrial(ctx, id)
}

// AdminEndModelTrial ends the running trial: adopt saves its set as the
// newest version, in use everywhere; else the stores go back.
func (a *App) AdminEndModelTrial(ctx context.Context, actor AdminActor, id int64, adopt bool) (*AssistModelTrial, error) {
	var raw []byte
	var status string
	if err := a.DB.QueryRow(ctx, `SELECT config, status FROM assist_model_trials WHERE id=$1`, id).Scan(&raw, &status); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if status != "running" {
		return nil, Err(http.StatusConflict, "ASSIST_TRIAL_ENDED", "the trial has ended")
	}
	m := defaultAssistModels("")
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	before, from, err := a.assistModelsNow(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		next := "stopped"
		var ver *int64
		if adopt {
			next = "adopted"
			var v int64
			if err := tx.QueryRow(ctx, `INSERT INTO assist_model_configs (config, note, created_by) VALUES ($1,$2,$3) RETURNING id`,
				jsonOf(m), fmt.Sprintf("trial #%d", id), nullID(actor.ID)).Scan(&v); err != nil {
				return err
			}
			if err := adminAudit(ctx, tx, actor, "assistant.models", "assistant", v, map[string]any{"from": from, "before": before, "after": m,
				"trial": id}); err != nil {
				return err
			}
			ver = &v
		}
		tag, err := tx.Exec(ctx, `UPDATE assist_model_trials SET status=$2, adopted_version=$3, ended_by=$4, ended_at=now()
			WHERE id=$1 AND status='running'`, id, next, ver, nullID(actor.ID))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "ASSIST_TRIAL_ENDED", "the trial has ended")
		}
		return adminAudit(ctx, tx, actor, "assistant.models_trial_"+next, "assistant", id, nil)
	})
	if err != nil {
		return nil, err
	}
	return a.modelTrial(ctx, id)
}

// ---- before saving: was it compared ----

// AssistCompared is what the models tab says before a set is saved (Q29):
// when the debug page last compared each step's model, and the last batch
// comparison that had this very set, with its totals beside the first set
// of that comparison.
type AssistCompared struct {
	Compared map[string]time.Time `json:"compared"`
	Run      *AssistComparedRun   `json:"run"`
}

// AssistComparedRun is the last batch comparison of the set.
type AssistComparedRun struct {
	ID        int64             `json:"id"`
	At        time.Time         `json:"at"`
	Label     string            `json:"label"`
	Cfg       int               `json:"cfg"`
	Total     AssistDebugTotal  `json:"total"`
	BaseLabel string            `json:"base_label"`
	Base      *AssistDebugTotal `json:"base"` // nil: the set was the first one
}

// AdminAssistCompared looks the set up among the debug page's comparisons.
func (a *App) AdminAssistCompared(ctx context.Context, in AssistModels) (*AssistCompared, error) {
	m, err := in.clean()
	if err != nil {
		return nil, err
	}
	out := &AssistCompared{Compared: map[string]time.Time{}}
	if err := a.assistCompared(ctx, out.Compared, m); err != nil {
		return nil, err
	}
	key := m.talkKey()
	rows, err := a.DB.Query(ctx, `SELECT id, configs, COALESCE(finished_at, created_at) FROM assist_debug_runs
		WHERE status='done' AND kind='batch' AND purpose='compare' ORDER BY id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	var run *AssistComparedRun
	var cfgs []AssistDebugConfig
	for rows.Next() && run == nil {
		var id int64
		var raw []byte
		var at time.Time
		if err := rows.Scan(&id, &raw, &at); err != nil {
			rows.Close()
			return nil, err
		}
		cfgs = nil
		if json.Unmarshal(raw, &cfgs) != nil {
			continue
		}
		for i, c := range cfgs {
			if c.Models.talkKey() == key {
				run = &AssistComparedRun{ID: id, At: at, Label: c.Label, Cfg: i}
				break
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if run == nil {
		return out, nil
	}
	items, err := a.debugItems(ctx, run.ID, "")
	if err != nil {
		return nil, err
	}
	totals := debugTotals(len(cfgs), items)
	run.Total = totals[run.Cfg]
	if run.Cfg > 0 {
		run.BaseLabel, run.Base = cfgs[0].Label, &totals[0]
	}
	out.Run = run
	return out, nil
}
