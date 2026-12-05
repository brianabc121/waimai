package app

import (
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/config"
)

func TestRelayBase(t *testing.T) {
	for _, c := range []struct{ protocol, in, want string }{
		{"anthropic", "https://relay.example.com", "https://relay.example.com"},
		{"anthropic", "https://relay.example.com/", "https://relay.example.com"},
		{"anthropic", "https://relay.example.com/v1", "https://relay.example.com"},
		{"anthropic", "https://relay.example.com/v1/messages", "https://relay.example.com"},
		{"anthropic", "https://relay.example.com/api/anthropic/", "https://relay.example.com/api/anthropic"},
		{"openai", "https://relay.example.com", "https://relay.example.com/v1"},
		{"openai", "https://relay.example.com/v1/", "https://relay.example.com/v1"},
		{"openai", "https://relay.example.com/v1/chat/completions", "https://relay.example.com/v1"},
		{"openai", "https://ark.example.com/api/v3", "https://ark.example.com/api/v3"},
		{"openai", " http://10.0.0.5:3000 ", "http://10.0.0.5:3000/v1"},
	} {
		got, err := relayBase(c.protocol, c.in)
		if err != nil || got != c.want {
			t.Errorf("relayBase(%s, %q) = %q, %v; want %q", c.protocol, c.in, got, err, c.want)
		}
	}
	// plain http only on this machine or a private network (SEC-13)
	for _, bad := range []string{"", "relay.example.com", "ftp://relay.example.com", "https://user:pw@relay.example.com", "https://", "http://relay.example.com", "http://8.8.8.8/v1"} {
		if _, err := relayBase("openai", bad); err == nil {
			t.Errorf("relayBase(%q) took it", bad)
		}
	}
}

func TestAICost(t *testing.T) {
	// list prices a million tokens: Opus 5.5 $4 / $20, cache reads $0.20,
	// writes a quarter over the input price; Haiku 5.5 $0.10 / $0.50
	for _, c := range []struct {
		model           string
		in, out, cr, cw int64
		want            string
		priced          bool
	}{
		{"claude-opus-5-5", 1_000_000, 0, 0, 0, "4.000000", true},
		{"anthropic/claude-opus-5.5", 1000, 1000, 0, 0, "0.024000", true},  // 0.004 + 0.020
		{"claude-opus-5-5", 0, 0, 1_000_000, 1_000_000, "5.200000", true},  // 0.20 + 5.00
		{"claude-haiku-5-5", 2_000_000, 1_000_000, 0, 0, "0.700000", true}, // 0.20 + 0.50
		{"claude-sonnet-5-5", 100, 10, 0, 0, "0.000300", true},             // 0.0002 + 0.0001
		{"gpt-relay", 100, 10, 0, 0, "0.000000", false},
		// a dated name is its family's, not one whose name starts the same
		// (review 58fcf7d L49): Fable 5 $10 in, Fable 5.2 $8 in
		{"claude-fable-5-20261001", 1_000_000, 0, 0, 0, "10.000000", true},
		{"claude-fable-5-2", 1_000_000, 0, 0, 0, "8.000000", true},
		{"claude-fable-5-2-20270101", 1_000_000, 0, 0, 0, "8.000000", true},
		{"claude-opus-5-5-20260601", 1_000_000, 0, 0, 0, "4.000000", true},
	} {
		got, ok := aiCost(c.model, c.in, c.out, c.cr, c.cw)
		if fmt.Sprintf("%.6f", got) != c.want || ok != c.priced {
			t.Errorf("aiCost(%s) = %.6f %v, want %s %v", c.model, got, ok, c.want, c.priced)
		}
	}
}

func TestReplyJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":1}`:                            `{"a":1}`,
		"```json\n{\"a\":1}\n```":            `{"a":1}`,
		"Here it is: {\"a\":{\"b\":2}} done": `{"a":{"b":2}}`,
		"no json":                            "no json",
	} {
		if got := replyJSON(in); got != want {
			t.Errorf("replyJSON(%q) = %q", in, got)
		}
	}
}

func TestDegrade(t *testing.T) {
	g := &relayLine{source: "relay", protocol: "openai", aiLearned: newAILearned()}
	o := g.first(aiRequest{MaxTokens: 32000, Schema: map[string]any{"type": "object"}})
	if o.schema != "json_schema" || !o.streamUsage || o.maxTokens != 32000 {
		t.Fatalf("first: %+v", o)
	}
	o, keys, ok := g.degrade(o, "max_tokens is too large: 32000 > 16384")
	if !ok || o.maxTokens != 16000 || keys[0] != "max_tokens:16000" || o.schema != "json_schema" {
		t.Fatalf("max_tokens: %+v %v", o, keys)
	}
	o, _, _ = g.degrade(o, "unknown field")
	o, _, _ = g.degrade(o, "unknown field")
	if o.schema != "prompt" {
		t.Fatalf("schema steps: %+v", o)
	}
	o, keys, ok = g.degrade(o, "unknown field")
	if !ok || o.streamUsage || keys[0] != "stream_usage" {
		t.Fatalf("stream usage: %+v", o)
	}
	if _, _, ok = g.degrade(o, "unknown field"); ok {
		t.Fatal("nothing is left to leave out")
	}
	g.learn([]string{"max_tokens:16000", "schema:json_schema"})
	if o := g.first(aiRequest{MaxTokens: 32000, Schema: map[string]any{}}); o.maxTokens != 16000 || o.schema != "json_object" {
		t.Fatalf("learned: %+v", o)
	}

	a := &relayLine{source: "anthropic", protocol: "anthropic", aiLearned: newAILearned()}
	o = a.first(aiRequest{MaxTokens: 100, Schema: map[string]any{}, Effort: "medium", Fallback: true})
	if !o.fallback || o.effort != "medium" || o.schema != "native" {
		t.Fatalf("anthropic first: %+v", o)
	}
	o, keys, _ = a.degrade(o, "fallbacks: unknown")
	if o.fallback || keys[0] != "fallback" || o.effort == "" {
		t.Fatalf("fallback: %+v", o)
	}
	o, keys, _ = a.degrade(o, "output_config: Extra inputs are not permitted")
	if o.effort != "" || o.schema != "prompt" || len(keys) != 2 {
		t.Fatalf("output_config: %+v %v", o, keys)
	}
	if r := (&relayLine{source: "relay", protocol: "anthropic", aiLearned: newAILearned()}).first(aiRequest{Fallback: true}); r.fallback {
		t.Fatal("a relay is not asked for Anthropic's fallback")
	}
}

func TestShortErrorHidesKeys(t *testing.T) {
	for _, s := range []string{"bad key sk-abcdef123456 given", "Authorization: Bearer abcdefgh12345678", "key=abcdefgh12345"} {
		if got := shortError(s); got == s || len(got) == 0 {
			t.Errorf("shortError(%q) = %q", s, got)
		}
	}
}

func TestShareLearned(t *testing.T) {
	relay := func(key string) *modelGateway {
		g, err := newModelGateway(config.Config{AIRelayBaseURL: "https://relay.example.com/v1", AIRelayAPIKey: key})
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	pool := map[string]*aiLearned{}
	old := relay("sk-one")
	shareLearned(pool, old)
	// a pool built for the same service before the old one learned
	// anything, and put in place while its call was still running
	same := relay("sk-one")
	shareLearned(pool, same)
	old.lines[0].learn([]string{"effort", "schema:native", "max_tokens:8192"})
	if l := same.lines[0]; !l.dropped["effort"] || !l.dropped["schema:native"] || l.maxOut != 8192 {
		t.Fatalf("the same relay forgot: %v %d", l.dropped, l.maxOut)
	}
	other := relay("sk-two")
	shareLearned(pool, other)
	if l := other.lines[0]; len(l.dropped) != 0 || l.maxOut != 0 {
		t.Fatalf("another key starts afresh: %v %d", l.dropped, l.maxOut)
	}
	off, _ := newModelGateway(config.Config{})
	shareLearned(pool, off)
	if len(pool) != 2 || off.on() {
		t.Fatalf("pool: %d", len(pool))
	}
}
