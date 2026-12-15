package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// The two ways a model service is spoken to: Anthropic's Messages API (the
// official SDK, at Anthropic itself or at a relay that speaks it) and the
// OpenAI Chat Completions format most relays offer.

// ---- Anthropic ----

// anthropicParams is the request in the Messages API's terms.
func anthropicParams(req aiRequest, o reqOpts) anthropic.MessageNewParams {
	var blocks []anthropic.ContentBlockParamUnion
	for _, p := range req.Parts {
		switch {
		case p.Data != nil && p.MediaType == "application/pdf":
			blocks = append(blocks, anthropic.NewDocumentBlock(anthropic.Base64PDFSourceParam{Data: base64.StdEncoding.EncodeToString(p.Data)}))
		case p.Data != nil:
			blocks = append(blocks, anthropic.NewImageBlockBase64(p.MediaType, base64.StdEncoding.EncodeToString(p.Data)))
		case p.Text == "":
			// the API turns an empty text block away (review 5b80f72 B23-5)
		default:
			tb := anthropic.TextBlockParam{Text: p.Text}
			if o.cache && p.Cache {
				tb.CacheControl = anthropic.NewCacheControlEphemeralParam()
			}
			blocks = append(blocks, anthropic.ContentBlockParamUnion{OfText: &tb})
		}
	}
	system := req.System
	if req.Schema != nil && o.schema == "prompt" {
		system += jsonInstruction(req.Schema)
	}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(req.Model),
		MaxTokens: int64(o.maxTokens),
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(blocks...)},
	}
	// no system prompt: none is sent, rather than an empty block
	if strings.TrimSpace(system) != "" {
		sys := anthropic.TextBlockParam{Text: system}
		if o.cache && req.CacheSystem {
			sys.CacheControl = anthropic.NewCacheControlEphemeralParam()
		}
		params.System = []anthropic.TextBlockParam{sys}
	}
	if o.effort != "" || o.schema == "native" {
		var oc anthropic.OutputConfigParam
		if o.effort != "" {
			oc.Effort = anthropic.OutputConfigEffort(o.effort)
		}
		if o.schema == "native" {
			oc.Format = anthropic.JSONOutputFormatParam{Schema: req.Schema}
		}
		params.OutputConfig = oc
	}
	if o.web {
		ws := anthropic.WebSearchTool20250305Param{MaxUses: anthropic.Int(webSearchMaxUses)}
		if p := req.Place; p.City != "" || p.Country != "" {
			if p.City != "" {
				ws.UserLocation.City = anthropic.String(p.City)
			}
			if len(p.Country) == 2 {
				ws.UserLocation.Country = anthropic.String(strings.ToUpper(p.Country))
			}
			if p.Timezone != "" {
				ws.UserLocation.Timezone = anthropic.String(p.Timezone)
			}
		}
		params.Tools = []anthropic.ToolUnionParam{{OfWebSearchTool20250305: &ws}}
	}
	return params
}

// webSearchMaxUses is the most searches one answer may make.
const webSearchMaxUses = 5

// anthropicResult is a finished message as the gateway returns it.
func anthropicResult(msg *anthropic.Message) *aiResult {
	res := &aiResult{Model: string(msg.Model), ID: msg.ID, InputTokens: msg.Usage.InputTokens, OutputTokens: msg.Usage.OutputTokens,
		CacheRead: msg.Usage.CacheReadInputTokens, CacheWrite: msg.Usage.CacheCreationInputTokens,
		UsageKnown: msg.Usage.InputTokens > 0 || msg.Usage.OutputTokens > 0}
	switch msg.StopReason {
	case anthropic.StopReasonRefusal:
		res.Stop = "refusal"
	case anthropic.StopReasonMaxTokens:
		res.Stop = "max_tokens"
	default:
		res.Stop = "end"
	}
	var text strings.Builder
	for _, b := range msg.Content {
		if b.Type != "text" {
			continue
		}
		text.WriteString(b.Text)
		// what a web search answer says it read (docs/GEO_DESIGN.md §8.3)
		for _, c := range b.Citations {
			switch c.Type {
			case "web_search_result_location":
				res.cite(c.URL, c.Title)
			case "search_result_location":
				res.cite(c.Source, c.Title)
			}
		}
	}
	res.Text = text.String()
	res.Searches = int(msg.Usage.ServerToolUse.WebSearchRequests)
	return res
}

// anthropicErr turns the SDK's error into the gateway's.
func anthropicErr(ctx context.Context, err error) *aiError {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		text := apiErr.Message
		if text == "" {
			text = apiErr.Error()
		}
		return aiErrorForStatus(apiErr.StatusCode, text, apiErr.RequestID)
	}
	return transportError(ctx, err)
}

// aiCallTimeout is the longest a request waits when its caller set no
// limit; a variable for the tests.
var aiCallTimeout = 5 * time.Minute

func (l *relayLine) anthropicOnce(ctx context.Context, req aiRequest, o reqOpts) (*aiResult, callMeta, error) {
	var meta callMeta
	params := anthropicParams(req, o)
	// a caller with no time limit gets the same as an OpenAI call: a relay
	// that holds the line without answering does not hold the key's place
	// for ever (review 5b80f72 B23-15)
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, aiCallTimeout)
		defer cancel()
	}
	opts := []option.RequestOption{option.WithMiddleware(func(r *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		res, err := next(r)
		if res != nil {
			meta.status, meta.upstream = res.StatusCode, requestIDOf(res.Header)
			meta.readLimits(res.Header)
		}
		return res, err
	})}
	if o.fallback {
		// Opus and Sonnet can decline a request; with the server-side
		// fallback another model answers inside the same call.
		opts = append(opts, option.WithHeaderAdd("anthropic-beta", "server-side-fallback-2026-07-01"),
			option.WithJSONSet("fallbacks", "default"))
	}
	stream := l.anth.Messages.NewStreaming(ctx, params, opts...)
	defer stream.Close()
	var msg anthropic.Message
	var err error
	for stream.Next() {
		if err = msg.Accumulate(stream.Current()); err != nil {
			break
		}
	}
	if err == nil {
		err = stream.Err()
	}
	if err != nil {
		return nil, meta, anthropicErr(ctx, err)
	}
	if meta.status == 0 {
		meta.status = http.StatusOK
	}
	return anthropicResult(&msg), meta, nil
}

// transportError is a call that got no answer: the connection, or the time
// ran out. Both may pass.
func transportError(ctx context.Context, err error) *aiError {
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		return &aiError{Code: "timeout", Transient: true, Msg: shortError(err.Error())}
	}
	return &aiError{Code: "network", Transient: true, Msg: shortError(err.Error())}
}

// ---- OpenAI Chat Completions ----

type openaiUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

type openaiChoice struct {
	Delta struct {
		Content     json.RawMessage    `json:"content"`
		Refusal     string             `json:"refusal"`
		Annotations []openaiAnnotation `json:"annotations"`
	} `json:"delta"`
	Message struct {
		Content     json.RawMessage    `json:"content"`
		Refusal     string             `json:"refusal"`
		Annotations []openaiAnnotation `json:"annotations"`
	} `json:"message"`
	FinishReason string `json:"finish_reason"`
}

// openaiAnnotation is a page OpenAI's search models cite.
type openaiAnnotation struct {
	Type        string `json:"type"`
	URLCitation struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	} `json:"url_citation"`
}

type openaiReply struct {
	ID      string         `json:"id"`
	Model   string         `json:"model"`
	Choices []openaiChoice `json:"choices"`
	Usage   *openaiUsage   `json:"usage"`
	Error   *openaiErrBody `json:"error"`
	// Perplexity's Sonar puts the pages it read beside the choices: the
	// addresses, and the search results with their titles.
	Citations     []string `json:"citations"`
	SearchResults []struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	} `json:"search_results"`
}

type openaiErrBody struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
}

// openaiText reads a content that is a string or a list of text parts.
func openaiText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

func (l *relayLine) openaiOnce(ctx context.Context, req aiRequest, o reqOpts) (*aiResult, callMeta, error) {
	var meta callMeta
	system := req.System
	if req.Schema != nil && o.schema != "json_schema" {
		system += jsonInstruction(req.Schema)
	}
	var content []map[string]any
	for _, p := range req.Parts {
		switch {
		case p.Data != nil && p.MediaType == "application/pdf":
			name := p.Filename
			if name == "" {
				name = "file.pdf"
			}
			content = append(content, map[string]any{"type": "file", "file": map[string]any{"filename": name,
				"file_data": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(p.Data)}})
		case p.Data != nil:
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{
				"url": "data:" + p.MediaType + ";base64," + base64.StdEncoding.EncodeToString(p.Data)}})
		default:
			content = append(content, map[string]any{"type": "text", "text": p.Text})
		}
	}
	body := map[string]any{
		"model":    req.Model,
		"stream":   true,
		"messages": []map[string]any{{"role": "system", "content": system}, {"role": "user", "content": content}},
	}
	if o.completionTokens {
		body["max_completion_tokens"] = o.maxTokens
	} else {
		body["max_tokens"] = o.maxTokens
	}
	if o.streamUsage {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	if o.web {
		// OpenAI's search models search with it; Perplexity searches anyway
		body["web_search_options"] = map[string]any{}
	}
	switch o.schema {
	case "json_schema":
		name := req.SchemaName
		if name == "" {
			name = "reply"
		}
		body["response_format"] = map[string]any{"type": "json_schema",
			"json_schema": map[string]any{"name": name, "strict": true, "schema": req.Schema}}
	case "json_object":
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, meta, &aiError{Code: "bad_request", Msg: err.Error()}
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, aiCallTimeout)
		defer cancel()
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, l.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, meta, &aiError{Code: "bad_request", Msg: err.Error()}
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "text/event-stream")
	if l.key != "" {
		hr.Header.Set("Authorization", "Bearer "+l.key)
	}
	resp, err := l.http.Do(hr)
	if err != nil {
		return nil, meta, transportError(ctx, err)
	}
	defer resp.Body.Close()
	meta.status, meta.upstream = resp.StatusCode, requestIDOf(resp.Header)
	meta.readLimits(resp.Header)
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, meta, aiErrorForStatus(resp.StatusCode, errorText(b), meta.upstream)
	}
	res := &aiResult{Stop: "end"}
	var text, refusal strings.Builder
	// finished: a choice said why it stopped, or the stream said [DONE]
	finished := false
	take := func(r *openaiReply) error {
		if r.Error != nil {
			return &aiError{Code: "server", Transient: true, Msg: shortError(r.Error.Message)}
		}
		if r.ID != "" {
			res.ID = firstRunes(r.ID, 120)
		}
		if r.Model != "" {
			res.Model = firstRunes(r.Model, 100)
		}
		titles := map[string]string{}
		for _, sr := range r.SearchResults {
			titles[sr.URL] = sr.Title
		}
		for _, u := range r.Citations {
			res.cite(u, titles[u])
		}
		for _, c := range r.Choices {
			for _, a := range append(c.Delta.Annotations, c.Message.Annotations...) {
				if a.Type == "url_citation" {
					res.cite(a.URLCitation.URL, a.URLCitation.Title)
				}
			}
			text.WriteString(openaiText(c.Delta.Content))
			text.WriteString(openaiText(c.Message.Content))
			refusal.WriteString(c.Delta.Refusal + c.Message.Refusal)
			if c.FinishReason != "" {
				finished = true
			}
			switch c.FinishReason {
			case "length":
				res.Stop = "max_tokens"
			case "content_filter":
				res.Stop = "refusal"
			}
		}
		if u := r.Usage; u != nil && (u.PromptTokens > 0 || u.CompletionTokens > 0) {
			cached := min(u.PromptTokensDetails.CachedTokens, u.PromptTokens)
			res.InputTokens, res.CacheRead, res.OutputTokens = u.PromptTokens-cached, cached, u.CompletionTokens
			res.UsageKnown = true
		}
		return nil
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 8<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			data, ok := strings.CutPrefix(line, "data:")
			if !ok {
				continue
			}
			data = strings.TrimSpace(data)
			if data == "[DONE]" {
				finished = true
				break
			}
			var chunk openaiReply
			if json.Unmarshal([]byte(data), &chunk) != nil {
				continue
			}
			if err := take(&chunk); err != nil {
				return nil, meta, err
			}
		}
		if err := sc.Err(); err != nil {
			return nil, meta, transportError(ctx, err)
		}
		// a stream cut off halfway is no answer: tried again, or on another
		// line, not kept as half a translation (review 58fcf7d M34)
		if !finished {
			return nil, meta, &aiError{Code: "server", Transient: true, Msg: "the stream stopped before the answer ended"}
		}
	} else {
		// a relay that answers in one piece although a stream was asked for
		b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return nil, meta, transportError(ctx, err)
		}
		var r openaiReply
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, meta, &aiError{Code: "bad_reply", Transient: true, Msg: "the reply is not JSON: " + shortError(string(b))}
		}
		if err := take(&r); err != nil {
			return nil, meta, err
		}
	}
	if refusal.Len() > 0 && text.Len() == 0 {
		res.Stop = "refusal"
	}
	res.Text = text.String()
	return res, meta, nil
}

// errorText is the message in an error reply of either format, or the body.
func errorText(b []byte) string {
	var e struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(b, &e) == nil {
		var inner openaiErrBody
		if json.Unmarshal(e.Error, &inner) == nil && inner.Message != "" {
			return inner.Message
		}
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return s
		}
		if e.Message != "" {
			return e.Message
		}
	}
	return string(b)
}

// ---- the models a service offers ----

// listModels asks the service which models it has, for the relay's test.
func (l *relayLine) listModels(ctx context.Context) ([]string, error) {
	var out []string
	if l.protocol == "anthropic" {
		iter := l.anth.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
		for iter.Next() {
			out = append(out, iter.Current().ID)
			if len(out) >= 300 {
				break
			}
		}
		if err := iter.Err(); err != nil {
			var apiErr *anthropic.Error
			if errors.As(err, &apiErr) {
				return nil, aiErrorForStatus(apiErr.StatusCode, apiErr.Message, apiErr.RequestID)
			}
			return nil, transportError(ctx, err)
		}
		return out, nil
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, l.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if l.key != "" {
		hr.Header.Set("Authorization", "Bearer "+l.key)
	}
	resp, err := l.http.Do(hr)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return nil, aiErrorForStatus(resp.StatusCode, errorText(b), requestIDOf(resp.Header))
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, &aiError{Code: "bad_reply", Msg: "the model list is not JSON"}
	}
	for _, m := range list.Data {
		if m.ID != "" && len(out) < 300 {
			out = append(out, m.ID)
		}
	}
	return out, nil
}

// probeBatch asks whether the service has the batch endpoint: a list of
// at most one batch. A 404 or 405 is no; any other answer but a 2xx is an
// error that says nothing.
func (l *relayLine) probeBatch(ctx context.Context) (bool, error) {
	path := l.baseURL + "/v1/messages/batches?limit=1"
	if l.protocol == "openai" {
		path = l.baseURL + "/batches?limit=1"
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return false, err
	}
	if l.key != "" {
		if l.protocol == "openai" {
			hr.Header.Set("Authorization", "Bearer "+l.key)
		} else {
			hr.Header.Set("x-api-key", l.key)
			hr.Header.Set("anthropic-version", "2023-06-01")
			if l.source == "relay" {
				hr.Header.Set("Authorization", "Bearer "+l.key)
			}
		}
	}
	resp, err := l.http.Do(hr)
	if err != nil {
		return false, transportError(ctx, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode/100 == 2:
		return true, nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return false, nil
	}
	return false, aiErrorForStatus(resp.StatusCode, errorText(b), requestIDOf(resp.Header))
}

// tinyPDF is a one-page PDF with the word OK, for a relay's test.
var tinyPDF = []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
	"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 100]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj\n" +
	"4 0 obj<</Length 36>>stream\nBT /F1 24 Tf 60 40 Td (OK) Tj ET\nendstream endobj\n" +
	"5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
