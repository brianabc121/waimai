package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type RecordOptions struct {
	Done       []string // "all" or chunk codes that finished
	Incomplete []string // chunks that ran but did not list every finding
	Date       string
	Finish     bool
}

// readFile reads the review written down so far (a variable for the tests).
var readFile = os.ReadFile

// Record writes the finished chunks of a plan into docs/reviews/coverage/<id>.json.
// It can run several times for one review (one usage window at a time): each
// run adds or replaces chunks, and -finish marks the review done.
func Record(root string, p *Plan, o RecordOptions) (string, *Review, error) {
	path := filepath.Join(root, coverageDir, p.ID+".json")
	r := &Review{ID: p.ID, Date: p.Date, Tool: p.Tool, Mode: p.Mode, Status: "running", Base: p.Base}
	// a review begins only where there is no file: any other trouble reading
	// it (a fault of the disk, no permission) was taken for that, and the
	// chunks written down before were written over (review 21f1e0c B33-13)
	b, err := readFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", nil, err
	}
	if err == nil {
		var old Review
		if err := json.Unmarshal(b, &old); err != nil {
			return "", nil, fmt.Errorf("%s: %w", path, err)
		}
		if old.Base != p.Base || old.Mode != p.Mode {
			return "", nil, fmt.Errorf("%s is a %s review of %s, not this plan (%s of %s)", path, old.Mode, old.Base, p.Mode, p.Base)
		}
		r = &old
	}
	if o.Date != "" {
		r.Date = o.Date
	}
	all := len(o.Done) == 1 && o.Done[0] == "all"
	done := map[string]bool{}
	for _, c := range o.Done {
		// "all,B05" wrote B05 down and said nothing of the rest (review
		// 21f1e0c B33-11)
		if c == "all" && !all {
			return "", nil, fmt.Errorf("-done all stands alone: give all, or the chunks' codes")
		}
		done[c] = true
	}
	inc := map[string]bool{}
	for _, c := range o.Incomplete {
		inc[c] = true
	}
	for c := range done {
		if c != "all" && findCode(p.Chunks, c) == nil {
			return "", nil, fmt.Errorf("chunk %s is not in the plan", c)
		}
	}
	for c := range inc {
		if findCode(p.Chunks, c) == nil {
			return "", nil, fmt.Errorf("chunk %s is not in the plan", c)
		}
	}
	for _, pc := range p.Chunks {
		if !all && !done[pc.Code] && !inc[pc.Code] {
			continue
		}
		cv := &Covered{Code: pc.Code, Level: pc.Level, Passes: pc.Passes, Flags: pc.Flags, Whole: pc.Whole, Diffs: pc.Diffs}
		switch {
		case inc[pc.Code]:
			cv.Incomplete = true
			cv.Note = "ran but did not list every finding; it is reviewed again next time"
		case !strings.Contains(pc.Flags, "--max-findings all"):
			cv.Incomplete = true
			cv.Note = "run without --max-findings all, so at most 10 findings came back; it is reviewed again next time"
		}
		replaced := false
		for i, old := range r.Chunks {
			if old.Code == pc.Code {
				r.Chunks[i] = cv
				replaced = true
			}
		}
		if !replaced {
			r.Chunks = append(r.Chunks, cv)
		}
	}
	if o.Finish {
		for _, pc := range p.Chunks {
			found := false
			for _, cv := range r.Chunks {
				if cv.Code == pc.Code {
					found = true
				}
			}
			if !found {
				return "", nil, fmt.Errorf("-finish: chunk %s has not been recorded", pc.Code)
			}
		}
		r.Status = "done"
	}
	if err := writeJSON(path, r); err != nil {
		return "", nil, err
	}
	return path, r, nil
}
