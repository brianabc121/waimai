package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// Config is docs/reviews/chunks.json: what counts as product code and how it
// is cut into chunks (one /code-review run each).
type Config struct {
	Scope struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	} `json:"scope"`
	// a chunk bigger than this many lines is cut in parts
	SplitLines int `json:"split_lines"`
	// in a "new" review, neighbouring chunks of one group share a run while together they stay within this many lines
	MergeUpTo int `json:"merge_up_to"`
	// a file whose unreviewed share is at least this is reviewed whole, not as a diff
	WholeRatio float64 `json:"whole_ratio"`
	// rough share of a five-hour usage window one run of a full-size chunk takes, by level
	Windows map[string]float64 `json:"windows_per_chunk"`
	Flags   struct {
		Full string `json:"full"`
		New  string `json:"new"`
	} `json:"flags"`
	Chunks []*ChunkRule `json:"chunks"`

	include, exclude []*regexp.Regexp
}

// ChunkRule is one chunk. The first chunk whose pattern matches a file owns it.
type ChunkRule struct {
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Level    string   `json:"level"`
	Money    bool     `json:"money,omitempty"`    // money, balances or stock: twice in a full review, merged only with money chunks
	Fallback bool     `json:"fallback,omitempty"` // catches what no rule named; new files here are listed
	Match    []string `json:"match"`

	re []*regexp.Regexp
}

const configPath = "docs/reviews/chunks.json"

func LoadConfig(root string) (*Config, error) {
	b, err := os.ReadFile(filepath.Join(root, configPath))
	if err != nil {
		return nil, err
	}
	return ParseConfig(b)
}

func ParseConfig(b []byte) (*Config, error) {
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", configPath, err)
	}
	comp := func(list []string) ([]*regexp.Regexp, error) {
		var out []*regexp.Regexp
		for _, s := range list {
			re, err := regexp.Compile(s)
			if err != nil {
				return nil, fmt.Errorf("%s: %q: %w", configPath, s, err)
			}
			out = append(out, re)
		}
		return out, nil
	}
	var err error
	if c.include, err = comp(c.Scope.Include); err != nil {
		return nil, err
	}
	if c.exclude, err = comp(c.Scope.Exclude); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, ch := range c.Chunks {
		if ch.Code == "" || seen[ch.Code] {
			return nil, fmt.Errorf("%s: chunk code %q empty or repeated", configPath, ch.Code)
		}
		seen[ch.Code] = true
		if _, ok := c.Windows[ch.Level]; !ok {
			return nil, fmt.Errorf("%s: chunk %s has level %q with no windows_per_chunk", configPath, ch.Code, ch.Level)
		}
		if ch.re, err = comp(ch.Match); err != nil {
			return nil, err
		}
	}
	if c.SplitLines <= 0 {
		c.SplitLines = 12000
	}
	if c.WholeRatio <= 0 {
		c.WholeRatio = 0.5
	}
	return &c, nil
}

// InScope says whether a path is product code a review looks at.
func (c *Config) InScope(path string) bool {
	in := false
	for _, re := range c.include {
		if re.MatchString(path) {
			in = true
			break
		}
	}
	if !in {
		return false
	}
	for _, re := range c.exclude {
		if re.MatchString(path) {
			return false
		}
	}
	return true
}

// ChunkOf names the chunk of an in-scope path, or nil when no rule takes it.
func (c *Config) ChunkOf(path string) *ChunkRule {
	for _, ch := range c.Chunks {
		for _, re := range ch.re {
			if re.MatchString(path) {
				return ch
			}
		}
	}
	return nil
}

func (c *Config) Chunk(code string) *ChunkRule {
	for _, ch := range c.Chunks {
		if ch.Code == code {
			return ch
		}
	}
	return nil
}

var levelRank = map[string]int{"low": 0, "medium": 1, "high": 2, "xhigh": 3, "max": 4}

func higher(a, b string) string {
	if levelRank[b] > levelRank[a] {
		return b
	}
	return a
}
