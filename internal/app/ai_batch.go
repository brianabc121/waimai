package app

import (
	"context"
	"encoding/json"
	"errors"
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
	// Veil: the placeholders of a private request and the details they
	// stand for, sealed (aiVeil); the answer gets them back when read
	Veil []byte `json:"veil,omitempty"`
}

// batchVeilWhat names a batch request's placeholders for the vault.
func batchVeilWhat(id string) string { return "ai_batches.veil:" + id }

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
	private := slices.ContainsFunc(jobs, func(j aiBatchJob) bool { return aiPrivate(j.Use) })
	if batch && same && !isStubModel(model) {
		if l := a.batchLine(ctx, model, private); l != nil {
			err := a.sendBatch(ctx, l, kind, jobs)
			var taken *batchTaken
			if err == nil {
				return nil
			} else if errors.As(err, &taken) {
				// the service has the batch and charges for it: asking each
				// again now would pay twice (review 58fcf7d H6)
				return err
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
func (a *App) batchLine(ctx context.Context, model string, private bool) *relayLine {
	g := a.aiGateway()
	if g == nil || !g.on() {
		return nil
	}
	if l := g.BatchLine(model, private); l != nil && l.protocol == "anthropic" {
		return l
	}
	if g.pooled || len(g.lines) == 0 || g.lines[0].protocol != "anthropic" || (private && !g.lines[0].chatOK) {
		return nil
	}
	var b string
	_ = a.DB.QueryRow(ctx, `SELECT batch FROM ai_service_info WHERE service=$1`, g.lines[0].serviceID()).Scan(&b)
	if b != "yes" {
		return nil
	}
	return g.lines[0]
}

// serviceBatch reports whether the model's batches have a line. The
// batches are the message assistant's work: only a line that may take
// customers' chats does.
func (a *App) serviceBatch(ctx context.Context, model string) bool {
	return a.batchLine(ctx, model, true) != nil
}

func (a *App) sendBatch(ctx context.Context, l *relayLine, kind string, jobs []aiBatchJob) error {
	stored := make([]aiBatchStored, len(jobs))
	reqs := make([]anthropic.MessageBatchNewParamsRequest, len(jobs))
	for _, j := range jobs {
		// a batch carries no tools and no fallback: such work is asked one
		// at a time (review 5b80f72 B23-12)
		if j.Req.WebSearch || j.Req.Fallback {
			return fmt.Errorf("a batch takes no web search and no fallback (%s)", j.ID)
		}
	}
	for i, j := range jobs {
		ref, _ := json.Marshal(j.Ref)
		u := j.Use
		u.Batch = true
		stored[i] = aiBatchStored{ID: j.ID, Use: u, Ref: ref}
		req := j.Req
		if aiPrivate(u) {
			v := newAIVeil(aiVeilWords(ctx))
			req = v.cover(req)
			if v.Hidden() > 0 {
				b, _ := json.Marshal(v.back)
				sealed, err := a.seal(ctx, "assist_log", batchVeilWhat(j.ID), b)
				if err != nil {
					return err
				}
				stored[i].Veil = sealed
			}
		}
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
	// From here the service has the batch: it is kept, or called off, but
	// never asked again one at a time (review 58fcf7d H6).
	bg := context.WithoutCancel(ctx)
	for try := 1; ; try++ {
		_, err = a.DB.Exec(bg, `INSERT INTO ai_batches (kind, line, external_id, model, status, items) VALUES ($1,$2,$3,$4,'sent',$5)`,
			kind, line, sent.ID, jobs[0].Req.Model, jsonOf(stored))
		if err == nil {
			return nil
		}
		if try == batchSaveTries {
			break
		}
		time.Sleep(time.Duration(try) * batchSaveWait)
	}
	// unsaved, its answers could never be read: call it off so the requests
	// not yet answered are not charged
	if _, cerr := l.anth.Messages.Batches.Cancel(bg, sent.ID, anthropic.MessageBatchCancelParams{}); cerr != nil {
		log.Printf("ai batch: %s: cancel %s: %v", kind, sent.ID, cerr)
	}
	return &batchTaken{id: sent.ID, err: err}
}

// batchSaveTries and batchSaveWait: how often, and how far apart, a batch
// the service took is saved before it is called off.
var (
	batchSaveTries = 3
	batchSaveWait  = 200 * time.Millisecond
)

// batchTaken says the service took a batch that could not be saved here.
type batchTaken struct {
	id  string
	err error
}

func (e *batchTaken) Error() string {
	return fmt.Sprintf("ai batch %s was taken but not saved (called off): %v", e.id, e.err)
}

func (e *batchTaken) Unwrap() error { return e.err }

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
	// taken by one worker for a while: another worker that polls in the
	// same minute reads (and bills) none of them twice (review 5b80f72 B23-9)
	rows, err := a.DB.Query(ctx, `UPDATE ai_batches SET checked_at = now() + make_interval(secs => $2)
		WHERE id IN (SELECT id FROM ai_batches WHERE status='sent'
			AND (checked_at IS NULL OR checked_at < now() - make_interval(secs => $1)) ORDER BY id LIMIT 5 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, line, external_id, model, items, created_at, billed_ids, read_ids`, aiBatchCheck.Seconds(), aiBatchLease.Seconds())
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
		billed  []string
		read    []string
	}
	var list []open
	for rows.Next() {
		var o open
		var raw []byte
		if err := rows.Scan(&o.id, &o.kind, &o.line, &o.ext, &o.model, &raw, &o.created, &o.billed, &o.read); err != nil {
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
	slices.SortFunc(list, func(x, y open) int { return int(x.id - y.id) })
	for _, o := range list {
		br := batchRead{id: o.id, kind: o.kind, line: o.line, ext: o.ext, model: o.model, items: o.items, created: o.created, billed: o.billed, read: o.read}
		done, err := a.readBatch(ctx, g, br)
		status, msg := "sent", ""
		switch {
		case err != nil && (errors.Is(err, errBatchLineGone) || time.Since(o.created) > batchPatience(err)):
			// given up: what waits for its answers is told they will not
			// come (review 5b80f72 B23-4)
			status, msg = "failed", shortError(err.Error())
			if gerr := a.batchGiveUp(ctx, br, msg); gerr != nil {
				log.Printf("ai batch %d: giving up: %v", o.id, gerr)
				status = "sent"
			}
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

// batchPatience is how old a batch may get before it is given up for err:
// not for want of a model service to ask, while the service at the other end
// still keeps its answers (review d70f746 B09…B23-13).
func batchPatience(err error) time.Duration {
	if errors.Is(err, errBatchNoService) {
		return 29 * 24 * time.Hour
	}
	return 30 * time.Hour
}

// batchRead is one batch out with the service, and how far it was read.
type batchRead struct {
	id                     int64
	kind, line, ext, model string
	items                  []aiBatchStored
	created                time.Time
	// the answers whose usage is recorded, and those their reader took
	billed, read []string
}

// readBatch reads one batch's answers once it ended; done is false while it
// is still at work. Each answer is billed once and read once: a read that
// stopped halfway goes on where it stopped (review 58fcf7d H6).
func (a *App) readBatch(ctx context.Context, g *modelGateway, o batchRead) (bool, error) {
	// no model service loaded now (its settings could not be read, the pool
	// is not up yet) says nothing of the batch's line: asked again later,
	// not given up with its answers paid for (review 21f1e0c B22b…B27-3)
	if g == nil {
		return false, errBatchNoService
	}
	// a batch is read on the line it went to
	var l *relayLine
	if id, err := strconv.ParseInt(o.line, 10, 64); err == nil && id != 0 {
		l = g.line(id)
	} else if g != nil && !g.pooled && len(g.lines) > 0 {
		l = g.lines[0]
	}
	// a key the administrator turned off still reads what it was paid for
	// (review 5b80f72 B23-4)
	if l == nil || l.protocol != "anthropic" {
		return false, errBatchLineGone
	}
	read := aiBatchReaders[o.kind]
	if read == nil {
		return false, fmt.Errorf("no reader for %s", o.kind)
	}
	b, err := l.anth.Messages.Batches.Get(ctx, o.ext, anthropic.MessageBatchGetParams{})
	if err != nil {
		return false, anthropicErr(ctx, err)
	}
	if b.ProcessingStatus != anthropic.MessageBatchProcessingStatusEnded {
		return false, nil
	}
	byID := map[string]aiBatchStored{}
	for _, it := range o.items {
		byID[it.ID] = it
	}
	billed, took := map[string]bool{}, map[string]bool{}
	for _, id := range o.billed {
		billed[id] = true
	}
	for _, id := range o.read {
		took[id] = true
	}
	// mark keeps that an answer was billed or read
	mark := func(col, id string) error {
		_, err := a.DB.Exec(context.WithoutCancel(ctx), `UPDATE ai_batches SET `+col+` = array_append(`+col+`, $2) WHERE id=$1`, o.id, id)
		return err
	}
	stream := l.anth.Messages.Batches.ResultsStreaming(ctx, o.ext, anthropic.MessageBatchResultsParams{})
	defer stream.Close()
	seen := map[string]bool{}
	for stream.Next() {
		r := stream.Current()
		it, ok := byID[r.CustomID]
		if !ok || seen[r.CustomID] {
			continue
		}
		seen[r.CustomID] = true
		if billed[it.ID] && took[it.ID] {
			continue
		}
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
		if !billed[it.ID] {
			// marked first: a stop in between leaves one answer unbilled,
			// never billed twice (review 5b80f72 B23-9)
			if err := mark("billed_ids", it.ID); err != nil {
				return false, err
			}
			if g.rec != nil {
				g.rec(uctx, l.record(uctx, callTrace{asked: o.model, route: "batch"}, "", 1, o.created, res, callMeta{status: 200}, rerr))
			}
		}
		if !took[it.ID] {
			got, gerr := res, rerr
			if got != nil {
				shown := *got
				if shown.Text, gerr = a.batchShow(ctx, it, got.Text); gerr != nil {
					got = nil
				} else {
					got = &shown
				}
			}
			if err := read(uctx, a, it.Ref, got, gerr); err != nil {
				return false, err
			}
			if err := mark("read_ids", it.ID); err != nil {
				return false, err
			}
		}
	}
	if err := stream.Err(); err != nil {
		return false, anthropicErr(ctx, err)
	}
	for _, it := range o.items {
		if !seen[it.ID] && !took[it.ID] {
			// a reader that failed is asked again later (review 5b80f72 B23-11)
			if err := read(withAIUse(ctx, it.Use), a, it.Ref, nil, &aiError{Code: "server", Msg: "no answer in the batch"}); err != nil {
				return false, err
			}
			if err := mark("read_ids", it.ID); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// errBatchLineGone: the key a batch went with is no longer in the pool.
var errBatchLineGone = errors.New("the line of the batch is gone")

// errBatchNoService: there is no model service to ask now.
var errBatchNoService = errors.New("no model service is loaded")

// aiBatchLease is how long a worker keeps a batch it reads.
const aiBatchLease = 25 * time.Minute

// batchGiveUp tells the readers of the answers not read that none will come.
func (a *App) batchGiveUp(ctx context.Context, o batchRead, why string) error {
	read := aiBatchReaders[o.kind]
	if read == nil {
		return nil
	}
	// as read by now: the read that just stopped halfway gave some of the
	// answers to their readers and wrote so, and o is from before it (review
	// 21f1e0c B22b…B27-4: those were told again, as failed)
	if err := a.DB.QueryRow(ctx, `SELECT read_ids FROM ai_batches WHERE id=$1`, o.id).Scan(&o.read); err != nil {
		return err
	}
	for _, it := range o.items {
		if slices.Contains(o.read, it.ID) {
			continue
		}
		if err := read(withAIUse(ctx, it.Use), a, it.Ref, nil, &aiError{Code: "server", Msg: "the batch was given up: " + why}); err != nil {
			return err
		}
		if _, err := a.DB.Exec(context.WithoutCancel(ctx), `UPDATE ai_batches SET read_ids = array_append(read_ids, $2) WHERE id=$1`, o.id, it.ID); err != nil {
			return err
		}
		o.read = append(o.read, it.ID)
	}
	return nil
}

// batchShow puts a private request's details back in its answer.
func (a *App) batchShow(ctx context.Context, it aiBatchStored, text string) (string, error) {
	if it.Veil == nil {
		return text, nil
	}
	b, err := a.open(ctx, batchVeilWhat(it.ID), it.Veil)
	if err != nil {
		return "", &aiError{Code: "server", Msg: "the placeholders of the answer cannot be read: " + shortError(err.Error())}
	}
	v := &aiVeil{back: map[string]string{}}
	if err := json.Unmarshal(b, &v.back); err != nil {
		return "", err
	}
	return v.show(text, true), nil
}
