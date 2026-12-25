package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Plan is what one review will look at, chunk by chunk.
type Plan struct {
	ID     string       `json:"id"`
	Mode   string       `json:"mode"`
	Base   string       `json:"base"`
	Date   string       `json:"date"`
	Tool   string       `json:"tool"`
	Chunks []*PlanChunk `json:"chunks"`
}

// PlanChunk is one /code-review run (twice when Passes is 2).
type PlanChunk struct {
	Code    string    `json:"code"`
	Title   string    `json:"title"`
	Level   string    `json:"level"`
	Passes  int       `json:"passes"`
	Flags   string    `json:"flags"`
	Money   bool      `json:"money,omitempty"`
	Lines   int       `json:"lines"`   // whole files plus the unreviewed lines of the diffs
	Windows float64   `json:"windows"` // rough share of five-hour usage windows
	Whole   []string  `json:"whole,omitempty"`
	Diffs   []DiffCov `json:"diffs,omitempty"`
}

type PlanOptions struct {
	Mode   string
	ID     string
	Chunks []string
	PRs    string
}

const defaultTool = "claude /code-review"

func MakePlan(repo *Repo, cfg *Config, led *Ledger, o PlanOptions) (*Plan, error) {
	if reviewNumber(o.ID) < 0 {
		return nil, fmt.Errorf("-id %q is not like R11", o.ID)
	}
	if led.Find(o.ID) != nil {
		return nil, fmt.Errorf("%s is already in the ledger; a new review takes %s", o.ID, led.NextID())
	}
	var p *Plan
	switch o.Mode {
	case "full":
		files, err := ScopeFiles(repo, cfg)
		if err != nil {
			return nil, err
		}
		p = planWhole(cfg, files, nil)
		noChunk(files, func(*FileState) bool { return true })
	case "new":
		scan, err := Scan(repo, cfg, led)
		if err != nil {
			return nil, err
		}
		p = planNew(repo, cfg, scan)
		// counted by status as not reviewed, and planned by nobody: said here
		// as a full review says it (review 21f1e0c B33-5)
		noChunk(scan.Files, (*FileState).Open)
	case "pick":
		if len(o.Chunks) == 0 && o.PRs == "" {
			return nil, fmt.Errorf("pick needs -chunks and/or -prs")
		}
		var err error
		p, err = planPick(repo, cfg, o)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("-mode %q: use new, full or pick", o.Mode)
	}
	p.ID, p.Mode, p.Base, p.Tool = o.ID, o.Mode, repo.Rev, defaultTool
	p.Date = time.Now().Format("2006-01-02")
	return p, nil
}

// planWhole reviews every file of the chunks (all chunks when only is nil) whole.
func planWhole(cfg *Config, files []*FileState, only map[string]bool) *Plan {
	p := &Plan{}
	for _, ch := range cfg.Chunks {
		if only != nil && !only[ch.Code] {
			continue
		}
		var mine []*FileState
		for _, f := range files {
			if f.Chunk == ch {
				mine = append(mine, f)
			}
		}
		if len(mine) == 0 {
			continue
		}
		passes := 1
		if ch.Money {
			passes = 2
		}
		var parts []*PlanChunk
		for _, part := range splitFiles(mine, cfg.SplitLines) {
			pc := &PlanChunk{Title: ch.Title, Level: ch.Level, Passes: passes, Flags: cfg.Flags.Full, Money: ch.Money}
			for _, f := range part {
				pc.Whole = append(pc.Whole, f.Path)
				pc.Lines += f.Lines
			}
			parts = append(parts, pc)
		}
		nameParts(parts, ch.Code)
		p.Chunks = append(p.Chunks, parts...)
	}
	setWindows(cfg, p)
	return p
}

// warn is where the plan says what it left out.
var warn io.Writer = os.Stderr

// noChunk names the files a plan leaves out because ChunkOf found nothing
// for them: chunks.json needs a fallback rule. Once a file, and by the
// command that makes a plan only: status has its own list of them (review
// d70f746 B33-6).
func noChunk(files []*FileState, in func(*FileState) bool) {
	said := map[string]bool{}
	for _, f := range files {
		if f.Chunk == nil && in(f) && !said[f.Path] {
			said[f.Path] = true
			fmt.Fprintf(warn, "reviewscope: %s is in no chunk: it is in no plan until docs/reviews/chunks.json has a rule for it\n", f.Path)
		}
	}
}

// splitFiles cuts a chunk into parts of about limit lines, keeping path order.
func splitFiles(files []*FileState, limit int) [][]*FileState {
	total := 0
	for _, f := range files {
		total += f.Lines
	}
	n := (total + limit - 1) / limit
	if n <= 1 {
		return [][]*FileState{files}
	}
	per := (total + n - 1) / n
	var parts [][]*FileState
	var cur []*FileState
	acc := 0
	for _, f := range files {
		// a part closes when it is nearer its even share without the next
		// file than with it, and always when the file takes it past the
		// limit: closed at the share whatever came, the last part took all
		// that was left, more than a run may be (review 21f1e0c B33-9)
		over := acc + f.Lines
		if len(cur) > 0 && (over > limit || over > per && len(parts) < n-1 && per-acc < over-per) {
			parts = append(parts, cur)
			cur, acc = nil, 0
		}
		cur = append(cur, f)
		acc += f.Lines
	}
	return append(parts, cur)
}

// nameParts gives parts of one chunk codes like B01a, B01b (B12a1, B12a2).
func nameParts(parts []*PlanChunk, code string) {
	if len(parts) == 1 {
		parts[0].Code = code
		return
	}
	last := code[len(code)-1]
	for i, pc := range parts {
		if last >= 'a' && last <= 'z' {
			pc.Code = code + strconv.Itoa(i+1)
		} else {
			pc.Code = code + string(rune('a'+i))
		}
		pc.Title = fmt.Sprintf("%s（%d/%d）", pc.Title, i+1, len(parts))
	}
}

// planNew reviews what nobody has: new or mostly new files whole, the rest as
// the unreviewed pull requests' changes.
func planNew(repo *Repo, cfg *Config, scan *ScanResult) *Plan {
	type acc struct {
		ch    *ChunkRule
		lines int
		whole []string
		diffs map[string][]string // commit -> files
	}
	byChunk := map[*ChunkRule]*acc{}
	for _, f := range scan.Files {
		if !f.Open() {
			continue
		}
		if f.Chunk == nil {
			continue
		}
		a := byChunk[f.Chunk]
		if a == nil {
			a = &acc{ch: f.Chunk, diffs: map[string][]string{}}
			byChunk[f.Chunk] = a
		}
		if !f.Seen() || f.Lines > 0 && float64(f.Unreviewed) >= cfg.WholeRatio*float64(f.Lines) {
			a.whole = append(a.whole, f.Path)
			a.lines += f.Lines
			continue
		}
		for _, c := range f.Commits {
			a.diffs[c] = append(a.diffs[c], f.NameIn(c))
		}
		a.lines += f.Unreviewed
		if f.Unreviewed == 0 {
			a.lines++ // only deletions: still a change to read
		}
	}
	var chunks []*PlanChunk
	for _, ch := range cfg.Chunks {
		a := byChunk[ch]
		if a == nil {
			continue
		}
		pc := &PlanChunk{Code: ch.Code, Title: ch.Title, Level: ch.Level, Passes: 1, Flags: cfg.Flags.New, Money: ch.Money, Lines: a.lines, Whole: a.whole}
		pc.Diffs = diffList(repo, a.diffs)
		chunks = append(chunks, pc)
	}
	p := &Plan{Chunks: mergeSmall(chunks, cfg.MergeUpTo)}
	for _, pc := range p.Chunks {
		sort.SliceStable(pc.Diffs, func(i, j int) bool { return newer(repo, pc.Diffs[j].Commit, pc.Diffs[i].Commit) })
	}
	setWindows(cfg, p)
	return p
}

func diffList(repo *Repo, m map[string][]string) []DiffCov {
	var out []DiffCov
	for c, files := range m {
		sort.Strings(files)
		out = append(out, DiffCov{Commit: c, PR: repo.CommitInfo(c).PR, Files: files})
	}
	sort.Slice(out, func(i, j int) bool { return newer(repo, out[j].Commit, out[i].Commit) })
	return out
}

// mergeSmall puts neighbouring chunks of the same group (backend B, pages F,
// migrations M, ...) into one run while together they stay within upTo lines.
// Money chunks only go with money chunks.
func mergeSmall(chunks []*PlanChunk, upTo int) []*PlanChunk {
	var out []*PlanChunk
	for _, pc := range chunks {
		if n := len(out); n > 0 && upTo > 0 {
			prev := out[n-1]
			if pc.Money == prev.Money && pc.Code[0] == prev.Code[0] && prev.Lines+pc.Lines <= upTo {
				prev.Code += "+" + pc.Code
				prev.Title += "；" + pc.Title
				prev.Level = higher(prev.Level, pc.Level)
				prev.Lines += pc.Lines
				prev.Whole = append(prev.Whole, pc.Whole...)
				prev.Diffs = mergeDiffs(prev.Diffs, pc.Diffs)
				continue
			}
		}
		out = append(out, pc)
	}
	return out
}

// mergeDiffs joins two chunks' diff lists, one entry per commit.
func mergeDiffs(a, b []DiffCov) []DiffCov {
	at := map[string]int{}
	for i, d := range a {
		at[d.Commit] = i
	}
	for _, d := range b {
		if i, ok := at[d.Commit]; ok {
			a[i].Files = append(a[i].Files, d.Files...)
			sort.Strings(a[i].Files)
			continue
		}
		at[d.Commit] = len(a)
		a = append(a, d)
	}
	return a
}

// planPick reviews named chunks whole and/or named pull requests' changes.
func planPick(repo *Repo, cfg *Config, o PlanOptions) (*Plan, error) {
	files, err := ScopeFiles(repo, cfg)
	if err != nil {
		return nil, err
	}
	p := &Plan{}
	if len(o.Chunks) > 0 {
		only := map[string]bool{}
		for _, c := range o.Chunks {
			if cfg.Chunk(c) == nil {
				return nil, fmt.Errorf("no chunk %s in %s", c, configPath)
			}
			only[c] = true
		}
		p.Chunks = append(p.Chunks, planWhole(cfg, files, only).Chunks...)
	}
	if o.PRs != "" {
		want, err := parsePRs(o.PRs)
		if err != nil {
			return nil, err
		}
		byPath := map[string]*FileState{}
		for _, f := range files {
			byPath[f.Path] = f
		}
		// then is the file's name in the commit, now its name today
		type change struct{ then, now string }
		type acc struct {
			whole map[string]bool
			diffs map[string][]change
			lines int
		}
		byChunk := map[*ChunkRule]*acc{}
		found, gave := map[int]bool{}, map[int]bool{}
		var lost []*FileState
		for i := len(repo.Commits) - 1; i >= 0; i-- { // oldest first
			c := repo.Commits[i]
			if !want[c.PR] {
				continue
			}
			found[c.PR] = true
			added, err := repo.Added(c.SHA)
			if err != nil {
				return nil, err
			}
			touched, err := repo.TouchedBy(c.SHA)
			if err != nil {
				return nil, err
			}
			for _, path := range touched {
				// the file under the name it has today: looked for under the
				// commit's name, one renamed since was "gone", and the plan
				// for its pull request was empty (review 21f1e0c B33-3)
				now, err := repo.NameNow(path, c)
				if err != nil {
					return nil, err
				}
				f := byPath[now]
				if f == nil {
					continue // not product code, or gone since
				}
				if f.Chunk == nil {
					lost = append(lost, f)
					continue
				}
				gave[c.PR] = true
				a := byChunk[f.Chunk]
				if a == nil {
					a = &acc{whole: map[string]bool{}, diffs: map[string][]change{}}
					byChunk[f.Chunk] = a
				}
				if added[path] {
					if !a.whole[now] {
						a.whole[now] = true
						a.lines += f.Lines
					}
					continue
				}
				a.diffs[c.SHA] = append(a.diffs[c.SHA], change{path, now})
				a.lines += 50 // rough: a pull request's change to one file
			}
		}
		var prs []int
		for pr := range want {
			prs = append(prs, pr)
		}
		sort.Ints(prs)
		for _, pr := range prs {
			if !found[pr] {
				return nil, fmt.Errorf("pull request #%d is not on this branch", pr)
			}
			if !gave[pr] {
				fmt.Fprintf(warn, "reviewscope: nothing of pull request #%d is in the plan: what it changed is gone or is not product code\n", pr)
			}
		}
		noChunk(lost, func(*FileState) bool { return true })
		var picked []*PlanChunk
		for _, ch := range cfg.Chunks {
			a := byChunk[ch]
			if a == nil {
				continue
			}
			pc := &PlanChunk{Code: ch.Code, Title: ch.Title, Level: ch.Level, Passes: 1, Flags: cfg.Flags.New, Money: ch.Money, Lines: a.lines}
			for path := range a.whole {
				pc.Whole = append(pc.Whole, path)
			}
			sort.Strings(pc.Whole)
			diffs := map[string][]string{}
			for c, fs := range a.diffs {
				for _, f := range fs {
					if !a.whole[f.now] {
						diffs[c] = append(diffs[c], f.then)
					}
				}
			}
			pc.Diffs = diffList(repo, diffs)
			if dup := findCode(p.Chunks, ch.Code); dup != nil {
				pc.Code += "-pr" // the chunk is also reviewed whole in this plan
			}
			picked = append(picked, pc)
		}
		// a few pull requests touch many chunks a little: one call per tiny chunk wastes usage
		p.Chunks = append(p.Chunks, mergeSmall(picked, cfg.MergeUpTo)...)
	}
	if len(p.Chunks) == 0 {
		return nil, fmt.Errorf("nothing to review: what was picked is gone or is not product code")
	}
	setWindows(cfg, p)
	return p, nil
}

func findCode(list []*PlanChunk, code string) *PlanChunk {
	for _, pc := range list {
		if pc.Code == code {
			return pc
		}
	}
	return nil
}

// maxPRRange is how many pull requests one range of -prs may name.
const maxPRRange = 5000

// parsePRs reads "483-493,497".
func parsePRs(s string) (map[int]bool, error) {
	out := map[int]bool{}
	for _, part := range splitList(s) {
		part = strings.TrimPrefix(part, "#")
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(strings.TrimPrefix(lo, "#"))
		if err != nil {
			return nil, fmt.Errorf("-prs %q: %w", s, err)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(strings.TrimPrefix(hi, "#")); err != nil {
				return nil, fmt.Errorf("-prs %q: %w", s, err)
			}
		}
		if b < a {
			a, b = b, a
		}
		// a slip of the hand (483-4930000000) filled memory until the tool
		// was killed (review 21f1e0c B33-14)
		if a < 1 || b-a >= maxPRRange {
			return nil, fmt.Errorf("-prs %q: %d-%d is not a range of pull requests (at most %d at once)", s, a, b, maxPRRange)
		}
		for n := a; n <= b; n++ {
			out[n] = true
		}
	}
	return out, nil
}

// setWindows guesses each chunk's share of five-hour usage windows: a run of
// a chunk of about 7,000 lines takes windows_per_chunk[level] (R7: about 8
// high chunks used up one window). Each review's real use, written in its
// summary, is what to tune windows_per_chunk with.
func setWindows(cfg *Config, p *Plan) {
	for _, pc := range p.Chunks {
		size := float64(pc.Lines) / 7000
		if size < 0.5 {
			size = 0.5 // a run reads the code around a diff too
		}
		if size > 1.5 {
			size = 1.5
		}
		pc.Windows = cfg.Windows[pc.Level] * size * float64(pc.Passes)
	}
}

func (p *Plan) Totals() (lines int, windows float64, levels map[string]int) {
	levels = map[string]int{}
	for _, pc := range p.Chunks {
		lines += pc.Lines
		windows += pc.Windows
		levels[pc.Level]++
	}
	return
}

// WritePlan writes plan.json and, for each chunk, <code>.txt (what to pass to
// /code-review) and <code>.diff (the unreviewed changes, when there are any).
//
// Everything is made before anything is written, and plan.json comes last: a
// plan that could not be made to its end left a plan.json that lists every
// chunk, and recording it wrote down as reviewed the chunks that had no
// files (review d70f746 B33-3).
func WritePlan(repo *Repo, p *Plan, dir string) error {
	type file struct{ name, text string }
	var files []file
	for _, pc := range p.Chunks {
		var paths []string
		for _, f := range pc.Whole {
			paths = append(paths, argPath("{ROOT}/"+f))
		}
		if len(pc.Diffs) > 0 {
			diff, err := chunkDiff(repo, pc)
			if err != nil {
				return err
			}
			files = append(files, file{pc.Code + ".diff", diff})
			paths = append(paths, "{ROOT}/.reviewscope/"+pc.Code+".diff")
		}
		files = append(files, file{pc.Code + ".txt", fmt.Sprintf("%s %s\npasses %d, about %d lines\n%s %s %s\n", pc.Code, pc.Title, pc.Passes,
			pc.Lines, pc.Level, pc.Flags, strings.Join(paths, " "))})
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// the files of a plan written here before go: a chunk no longer in the
	// plan was run from its old .txt, and a chunk now reviewed whole was
	// handed its old .diff (review 21f1e0c B33-10)
	if old, err := ReadPlan(dir); err == nil {
		for _, pc := range old.Chunks {
			for _, name := range []string{"plan.json", pc.Code + ".txt", pc.Code + ".diff"} {
				if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
		}
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.text), 0o644); err != nil {
			return err
		}
	}
	return writeJSON(filepath.Join(dir, "plan.json"), p)
}

// argPath is a path as one word of /code-review's arguments: in quotes when
// it has a space in it.
func argPath(p string) string {
	if strings.ContainsAny(p, " \t") {
		return `"` + p + `"`
	}
	return p
}

func chunkDiff(repo *Repo, pc *PlanChunk) (string, error) {
	var b strings.Builder
	b.WriteString("# 说明：这份文件是下面这些 pull request 对已有文件的改动（git show 原样输出），以前的审查没看过。\n")
	b.WriteString("# 只审这些改动和它们带来的影响（调用方、同一文件里依赖它的代码）；完整代码在同一个仓库里，按文件名去看上下文。\n")
	b.WriteString("# This file holds changes (git show output) that no earlier review saw. Review these changes and what they affect;\n")
	b.WriteString("# read the full files in the same repository for context.\n\n")
	for _, d := range pc.Diffs {
		c := repo.CommitInfo(d.Commit)
		// with the name before, a renaming with changes reads as that and
		// not as a new file
		if err := repo.readMoves(); err != nil {
			return "", err
		}
		patch, err := repo.Show(d.Commit, append(append([]string{}, d.Files...), repo.OldNames(d.Commit, d.Files)...)...)
		if err != nil {
			return "", err
		}
		// a change the plan lists and cannot show would be written down as
		// reviewed with nobody having read it
		if strings.TrimSpace(patch) == "" {
			return "", fmt.Errorf("chunk %s: commit %s has no change to %s to show", pc.Code, d.Commit[:12], strings.Join(d.Files, ", "))
		}
		fmt.Fprintf(&b, "======== %s %s（commit %s）\n%s\n", c.Label(), c.Subject, d.Commit[:12], patch)
	}
	return b.String(), nil
}

func ReadPlan(dir string) (*Plan, error) {
	b, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		return nil, err
	}
	var p Plan
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}
