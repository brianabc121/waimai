package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

// Review is one docs/reviews/coverage/R<n>.json: what one review looked at.
type Review struct {
	ID     string     `json:"id"`
	Date   string     `json:"date"`
	Tool   string     `json:"tool"`
	Mode   string     `json:"mode"`   // full, new or pick
	Status string     `json:"status"` // running (some chunks still to run) or done
	Base   string     `json:"base"`   // the commit the review looked at
	Note   string     `json:"note,omitempty"`
	Chunks []*Covered `json:"chunks"`
}

// Covered is one chunk of a review.
type Covered struct {
	Code   string `json:"code"`
	Level  string `json:"level"`
	Passes int    `json:"passes"`
	Flags  string `json:"flags"`
	// ran, but did not list every finding: it does not count as reviewed
	Incomplete bool      `json:"incomplete,omitempty"`
	Note       string    `json:"note,omitempty"`
	Whole      []string  `json:"whole,omitempty"` // files seen whole, as they were at Base
	Diffs      []DiffCov `json:"diffs,omitempty"` // pull requests whose change to these files was seen
}

type DiffCov struct {
	Commit string   `json:"commit"`
	PR     int      `json:"pr,omitempty"`
	Files  []string `json:"files"` // paths as they were in that commit
}

const coverageDir = "docs/reviews/coverage"

// Ledger is every review, oldest first.
type Ledger struct {
	Reviews []*Review
}

var idRe = regexp.MustCompile(`^R(\d+)$`)

func reviewNumber(id string) int {
	m := idRe.FindStringSubmatch(id)
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func LoadLedger(root string) (*Ledger, error) {
	l := &Ledger{}
	files, err := filepath.Glob(filepath.Join(root, coverageDir, "R*.json"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var r Review
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if reviewNumber(r.ID) < 0 {
			return nil, fmt.Errorf("%s: id %q is not like R11", f, r.ID)
		}
		l.Reviews = append(l.Reviews, &r)
	}
	sort.Slice(l.Reviews, func(i, j int) bool { return reviewNumber(l.Reviews[i].ID) < reviewNumber(l.Reviews[j].ID) })
	return l, nil
}

func (l *Ledger) Find(id string) *Review {
	for _, r := range l.Reviews {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// LastFull is the newest finished review that looked at the whole
// repository. One still running (two chunks of sixty written down) is not
// it: status said "the last full review" of it, and prs listed only what
// came after its base (review 21f1e0c B33-7).
func (l *Ledger) LastFull() *Review {
	for i := len(l.Reviews) - 1; i >= 0; i-- {
		if l.Reviews[i].Mode == "full" && l.Reviews[i].Status == "done" {
			return l.Reviews[i]
		}
	}
	return nil
}

// NextID is the number for a new review.
func (l *Ledger) NextID() string {
	n := 0
	for _, r := range l.Reviews {
		if k := reviewNumber(r.ID); k > n {
			n = k
		}
	}
	return fmt.Sprintf("R%d", n+1)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
