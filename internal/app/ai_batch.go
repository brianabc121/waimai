package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"strconv"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// Batches (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §4.4): work that need not
// be answered at once (learning, customer memory, trial answers, upkeep of
// the knowledge, the weekly report) goes to the model service as one batch,
// at half the price, and the answers come back within a day. A service that
// takes no batches (an OpenAI-format relay, a relay without the endpoint)
// answers the same work one call at a time, at the full price.

// aiBatchJob is one piece of work for a batch.
type aiBatchJob struct {
	// ID tells the answers apart within the batch.
	ID string
	// Use is what the usage record says of the call.
	Use AIUse
	// Ref is what the reader needs to put the answer to use.
	Ref any
	Req aiRequest
}

// aiBatchReader puts one answer to use: res is nil when err says why there
// is none.
type aiBatchReader func(ctx context.Context, a *App, ref json.RawMessage, res *aiResult, err error) error

// aiBatchReaders are the kinds of batch work, by name.
var aiBatchReaders = map[string]aiBatchReader{}

type aiBatchStored struct {
	ID  string          `json:"id"`
	Use AIUse           `json:"use"`
	Ref json.RawMessage `json:"ref"`
}

// aiBatch sends the jobs as one batch when a line of the pool takes batches
// and the platform let them (batch true), else asks for each now.
func (a *App) aiBatch(ctx context.Context, kind string, batch bool, jobs []aiBatchJob) error {
	read := aiBatchReaders[kind]
	if read == nil {
		return fmt.Errorf("ai batch: no reader for %s", kind)
	}
	if len(jobs) == 0 {
		return nil
	}
	g := a.aiGateway()
	model := jobs[0].Req.Model
	same := !slices.ContainsFunc(jobs, func(j aiBatchJob) bool { return j.Req.Model != model })
	if batch && same && !isStubModel(model) {
		if l := a.batchLine(ctx, model); l != nil {
			err := a.sendBatch(ctx, l, kind, jobs)
			if err == nil {
				return nil
			}
			log.Printf("ai batch: %s: sent one by one: %v", kind, err)
		}
	}
	for _, j := range jobs {
		ref, _ := json.Marshal(j.Ref)
		var res *aiResult
		var err error
		if isStubModel(j.Req.Model) {
			err = fmt.Errorf("the stand-in model answers no batch work")
		} else {
			res, err = g.Call(withAIUse(ctx, j.Use), j.Req)
		}
		if rerr := read(ctx, a, ref, res, err); rerr != nil {
			return rerr
		}
	}
	return nil
}

// batchLine is the line a batch of the model goes to: a relay whose test
// found the batch endpoint (the pool's BatchLine), or the environment's
// Anthropic-format service when its last test did. Only the Anthropic
// format is sent batches.
func (a *App) batchLine(ctx context.Context, model string) *relayLine {
	g := a.aiGateway()
	if g == nil || !g.on() {
		return nil
	}
	if l := g.BatchLine(model); l != nil && l.protocol == "anthropic" {
		return l
	}
	if g.pooled || len(g.lines) == 0 || g.lines[0].protocol != "anthropic" {
		return nil
	}
	var b string
	_ = a.DB.QueryRow(ctx, `SELECT batch FROM ai_service_info WHERE service=$1`, g.lines[0].serviceID()).Scan(&b)
	if b != "yes" {
		return nil
	}
	return g.lines[0]
}

// serviceBatch reports whether the model's batches have a line.
func (a *App) serviceBatch(ctx context.Context, model string) bool {
	return a.batchLine(ctx, model) != nil
}

func (a *App) sendBatch(ctx context.Context, l *relayLine, kind string, jobs []aiBatchJob) error {
	stored := make([]aiBatchStored, len(jobs))
	reqs := make([]anthropic.MessageBatchNewParamsRequest, len(jobs))
	for i, j := range jobs {
		ref, _ := json.Marshal(j.Ref)
		u := j.Use
		u.Batch = true
		stored[i] = aiBatchStored{ID: j.ID, Use: u, Ref: ref}
		req := j.Req
		o := l.first(req)
		req.Model = l.sentName(req.Model)
		p := anthropicParams(req, o)
		reqs[i] = anthropic.MessageBatchNewParamsRequest{CustomID: j.ID, Params: anthropic.MessageBatchNewParamsRequestParams{
			Model: p.Model, MaxTokens: p.MaxTokens, System: p.System, Messages: p.Messages, OutputConfig: p.OutputConfig}}
	}
	sent, err := l.anth.Messages.Batches.New(ctx, anthropic.MessageBatchNewParams{Requests: reqs})
	if err != nil {
		return anthropicErr(ctx, err)
	}
	line := ""
	if l.keyID != 0 {
		line = strconv.FormatInt(l.keyID, 10)
	}
	_, err = a.DB.Exec(context.WithoutCancel(ctx), `INSERT INTO ai_batches (kind, line, external_id, model, status, items) VALUES ($1,$2,$3,$4,'sent',$5)`,
		kind, line, sent.ID, jobs[0].Req.Model, jsonOf(stored))
	return err
}

// probeBatchOf asks a service whether it has the batch endpoint: yes, no,
// or "" when the answer said nothing either way.
func probeBatchOf(ctx context.Context, l *relayLine) string {
	if l == nil {
		return ""
	}
	if l.protocol != "anthropic" {
		return "no"
	}
	ok, err := l.probeBatch(ctx)
	switch {
	case err != nil:
		return ""
	case ok:
		return "yes"
	}
	return "no"
}

// aiBatchCheck is how often the worker asks about a batch that is out.
const aiBatchCheck = 5 * time.Minute

// AIBatchPoll reads the answers of the batches that ended (the worker).
func (a *App) AIBatchPoll(ctx context.Context) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, kind, line, external_id, model, items, created_at FROM ai_batches WHERE status='sent'
		AND (checked_at IS NULL OR checked_at < now() - make_interval(secs => $1)) ORDER BY id LIMIT 5`, aiBatchCheck.Seconds())
	if err != nil {
		return 0, err
	}
	type open struct {
		id      int64
		kind    string
		line    string
		ext     string
		model   string
		items   []aiBatchStored
		created time.Time
	}
	var list []open
	for rows.Next() {
		var o open
		var raw []byte
		if err := rows.Scan(&o.id, &o.kind, &o.line, &o.ext, &o.model, &raw, &o.created); err != nil {
			rows.Close()
			return 0, err
		}
		_ = json.Unmarshal(raw, &o.items)
		list = append(list, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	g := a.aiGateway()
	n := 0
	for _, o := range list {
		done, err := a.readBatch(ctx, g, o.kind, o.line, o.ext, o.model, o.items, o.created)
		status, msg := "sent", ""
		switch {
		case err != nil && time.Since(o.created) > 30*time.Hour:
			status, msg = "failed", shortError(err.Error())
		case err != nil:
			log.Printf("ai batch %d: %v", o.id, err)
		case done:
			status = "done"
			n++
		}
		if _, err := a.DB.Exec(ctx, `UPDATE ai_batches SET status=$2, error=$3, checked_at=now(),
				done_at = CASE WHEN $2 <> 'sent' THEN now() END WHERE id=$1`, o.id, status, msg); err != nil {
			return n, err
		}
	}
	return n, nil
}

// readBatch reads one batch's answers once it ended; done is false while it
// is still at work.
func (a *App) readBatch(ctx context.Context, g *modelGateway, kind, line, ext, model string, items []aiBatchStored, created time.Time) (bool, error) {
	// a batch is read on the line it went to
	var l *relayLine
	if id, err := strconv.ParseInt(line, 10, 64); err == nil && id != 0 {
		l = g.line(id)
	} else if g != nil && !g.pooled && len(g.lines) > 0 {
		l = g.lines[0]
	}
	if l == nil || !l.on() || l.protocol != "anthropic" {
		return false, fmt.Errorf("the line of the batch is gone or off")
	}
	read := aiBatchReaders[kind]
	if read == nil {
		return false, fmt.Errorf("no reader for %s", kind)
	}
	b, err := l.anth.Messages.Batches.Get(ctx, ext, anthropic.MessageBatchGetParams{})
	if err != nil {
		return false, anthropicErr(ctx, err)
	}
	if b.ProcessingStatus != anthropic.MessageBatchProcessingStatusEnded {
		return false, nil
	}
	byID := map[string]aiBatchStored{}
	for _, it := range items {
		byID[it.ID] = it
	}
	stream := l.anth.Messages.Batches.ResultsStreaming(ctx, ext, anthropic.MessageBatchResultsParams{})
	defer stream.Close()
	seen := map[string]bool{}
	for stream.Next() {
		r := stream.Current()
		it, ok := byID[r.CustomID]
		if !ok || seen[r.CustomID] {
			continue
		}
		seen[r.CustomID] = true
		var res *aiResult
		var rerr error
		if r.Result.Type == "succeeded" {
			res = anthropicResult(&r.Result.Message)
		} else {
			msg := r.Result.Type
			if r.Result.Error.Error.Message != "" {
				msg += ": " + r.Result.Error.Error.Message
			}
			rerr = &aiError{Code: "server", Msg: shortError(msg)}
		}
		uctx := withAIUse(ctx, it.Use)
		if g.rec != nil {
			g.rec(uctx, l.record(uctx, callTrace{asked: model, route: "batch"}, "", 1, created, res, callMeta{status: 200}, rerr))
		}
		if err := read(uctx, a, it.Ref, res, rerr); err != nil {
			return false, err
		}
	}
	if err := stream.Err(); err != nil {
		return false, anthropicErr(ctx, err)
	}
	for _, it := range items {
		if !seen[it.ID] {
			_ = read(withAIUse(ctx, it.Use), a, it.Ref, nil, &aiError{Code: "server", Msg: "no answer in the batch"})
		}
	}
	return true, nil
}
