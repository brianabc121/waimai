package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// FileState is one product-code file at rev and how much of it nobody reviewed.
type FileState struct {
	Path       string
	Chunk      *ChunkRule
	Lines      int
	Unreviewed int            // lines whose pull request's change to this file nobody saw
	ByCommit   map[string]int // the same lines, by the commit that wrote them
	Commits    []string       // commits whose change to this file nobody saw, oldest first (deletions too)
	Since      string         // the newest commit the whole file was reviewed at; "" if never
	OldPaths   []string       // what the file was called at those reviews, when it was renamed since
	// PathAt is what the file was called in a commit of Commits, when not Path
	PathAt map[string]string
}

// NameIn is the file's name in one of its commits: what git show is asked
// for, and what the ledger keeps. Asked for under today's name, a commit
// from before a renaming showed nothing, and its change was written down as
// reviewed (review 21f1e0c B33-1).
func (f *FileState) NameIn(commit string) string {
	if p := f.PathAt[commit]; p != "" {
		return p
	}
	return f.Path
}

// Seen says whether a review ever looked at the whole file.
func (f *FileState) Seen() bool { return f.Since != "" }

// Open says whether something in the file still needs a review.
func (f *FileState) Open() bool { return f.Unreviewed > 0 || len(f.Commits) > 0 }

// ScanResult is every product-code file at rev.
type ScanResult struct {
	Files  []*FileState
	ByPath map[string]*FileState
}

// coverage is the ledger turned into lookups at rev.
type coverage struct {
	whole map[string][]string          // path at rev -> commits it was reviewed whole at
	old   map[string]map[string]string // path at rev -> base -> path at that base
	pairs map[string]map[string]bool   // commit -> paths (as in that commit) whose change was reviewed
}

func buildCoverage(repo *Repo, led *Ledger) (*coverage, error) {
	cov := &coverage{whole: map[string][]string{}, old: map[string]map[string]string{}, pairs: map[string]map[string]bool{}}
	for _, r := range led.Reviews {
		var base string
		for _, ch := range r.Chunks {
			if ch.Incomplete {
				continue
			}
			if len(ch.Whole) > 0 && base == "" {
				b, err := repo.Resolve(r.Base)
				if err != nil {
					return nil, fmt.Errorf("%s: base %s: %w", r.ID, r.Base, err)
				}
				base = b
			}
			if len(ch.Whole) > 0 {
				_, ren, err := repo.ChangedSince(base)
				if err != nil {
					return nil, err
				}
				for _, p := range ch.Whole {
					np := p
					if to, ok := ren[p]; ok {
						if to == "" {
							continue // deleted since
						}
						np = to
					}
					cov.whole[np] = append(cov.whole[np], base)
					if np != p {
						if cov.old[np] == nil {
							cov.old[np] = map[string]string{}
						}
						cov.old[np][base] = p
					}
				}
			}
			for _, d := range ch.Diffs {
				sha := d.Commit
				if len(sha) != 40 {
					s, err := repo.Resolve(sha)
					if err != nil {
						return nil, fmt.Errorf("%s: diff commit %s: %w", r.ID, d.Commit, err)
					}
					sha = s
				}
				if cov.pairs[sha] == nil {
					cov.pairs[sha] = map[string]bool{}
				}
				for _, f := range d.Files {
					cov.pairs[sha][f] = true
				}
			}
		}
	}
	return cov, nil
}

// LineCounts counts the lines of every text file at rev in one go.
func LineCounts(repo *Repo) (map[string]int, error) {
	out, err := runGit(repo.Root, "grep", "-I", "-c", "-z", "-e", "", repo.Rev, "--", ".")
	if err != nil {
		if strings.Contains(err.Error(), "exit status 1") {
			return map[string]int{}, nil
		}
		return nil, err
	}
	counts := map[string]int{}
	prefix := repo.Rev + ":"
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		name, num, ok := strings.Cut(line, "\x00")
		if !ok {
			continue
		}
		name = strings.TrimPrefix(name, prefix)
		n, err := strconv.Atoi(strings.TrimSpace(num))
		if err != nil {
			continue
		}
		counts[name] = n
	}
	return counts, nil
}

// ScopeFiles is every product-code file at rev with its chunk and size.
func ScopeFiles(repo *Repo, cfg *Config) ([]*FileState, error) {
	all, err := repo.Files()
	if err != nil {
		return nil, err
	}
	counts, err := LineCounts(repo)
	if err != nil {
		return nil, err
	}
	var out []*FileState
	for _, p := range all {
		if !cfg.InScope(p) {
			continue
		}
		out = append(out, &FileState{Path: p, Chunk: cfg.ChunkOf(p), Lines: counts[p], ByCommit: map[string]int{}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// Scan works out, for every product-code file at rev, which lines and which
// pull requests' changes no review has looked at.
func Scan(repo *Repo, cfg *Config, led *Ledger) (*ScanResult, error) {
	cov, err := buildCoverage(repo, led)
	if err != nil {
		return nil, err
	}
	files, err := ScopeFiles(repo, cfg)
	if err != nil {
		return nil, err
	}
	res := &ScanResult{Files: files, ByPath: map[string]*FileState{}}
	for _, fs := range files {
		res.ByPath[fs.Path] = fs
		if err := scanFile(repo, cov, fs); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func scanFile(repo *Repo, cov *coverage, fs *FileState) error {
	bases := cov.whole[fs.Path]
	// the newest of the commits the whole file was reviewed at
	for _, b := range bases {
		if fs.Since == "" || newer(repo, b, fs.Since) {
			fs.Since = b
		}
	}
	for _, b := range bases {
		if old := cov.old[fs.Path][b]; old != "" {
			fs.OldPaths = appendNew(fs.OldPaths, old)
		}
	}
	if fs.Since != "" {
		changed, _, err := repo.ChangedSince(fs.Since)
		if err != nil {
			return err
		}
		if !changed[fs.Path] {
			return nil // the same as when it was reviewed
		}
	}
	blame, total, err := repo.Blame(fs.Path)
	if err != nil {
		return err
	}
	fs.Lines = total
	fs.PathAt = map[string]string{}
	for _, bl := range blame {
		if ok, err := reviewed(repo, cov, bases, bl.Commit, bl.Path, fs.Path); err != nil {
			return err
		} else if ok {
			continue
		}
		fs.Unreviewed += bl.Lines
		fs.ByCommit[bl.Commit] += bl.Lines
		if bl.Path != fs.Path {
			fs.PathAt[bl.Commit] = bl.Path
		}
	}
	// every change since the last whole review, deletions included, that
	// nobody saw: under every name the file had on the way
	lin, err := repo.Lineage(fs.Path)
	if err != nil {
		return err
	}
	paths := []string{fs.Path}
	moved := map[string]bool{}
	for _, mv := range lin {
		paths = appendNew(paths, mv.Old)
		moved[mv.Commit] = mv.Pure
	}
	for _, p := range fs.OldPaths {
		paths = appendNew(paths, p)
	}
	touching, err := repo.Touching(fs.Since, paths...)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, c := range touching {
		// a commit to another file that had one of the names is not this file's
		at := repo.NameAt(fs.Path, lin, c)
		if ok, err := repo.Touches(c, at); err != nil {
			return err
		} else if !ok {
			continue
		}
		if ok, err := pairCovered(repo, cov, c, at, fs.Path); err != nil {
			return err
		} else if ok {
			continue
		}
		if fs.ByCommit[c] == 0 && moved[c] {
			continue // moved, not changed
		}
		fs.Commits = append(fs.Commits, c)
		seen[c] = true
		if at != fs.Path {
			fs.PathAt[c] = at
		}
	}
	// lines blame gives to commits off the first-parent line (old merges)
	var extra []string
	for c := range fs.ByCommit {
		if !seen[c] {
			extra = append(extra, c)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		fs.Commits = append(extra, fs.Commits...)
	}
	return nil
}

func reviewed(repo *Repo, cov *coverage, bases []string, commit, pathThen, pathNow string) (bool, error) {
	for _, b := range bases {
		if ok, err := repo.Contains(b, commit); err == nil && ok {
			return true, nil
		}
	}
	return pairCovered(repo, cov, commit, pathThen, pathNow)
}

// pairCovered says whether a commit's change to a file was reviewed: under
// the name the file had in it (then). A ledger from before NameIn has it
// under today's name (now): that counts where the commit changed no file of
// that name. Any other name the file had on the way may have been another
// file's by then, whose review says nothing of this one (review d70f746
// B33-2).
func pairCovered(repo *Repo, cov *coverage, commit, then, now string) (bool, error) {
	p := cov.pairs[commit]
	switch {
	case p[then]:
		return true, nil
	case then == now || !p[now]:
		return false, nil
	}
	other, err := repo.Touches(commit, now)
	return !other && err == nil, err
}

// newer says whether commit a came after b.
func newer(repo *Repo, a, b string) bool {
	ca, cb := repo.CommitInfo(a), repo.CommitInfo(b)
	if ca.Index >= 0 && cb.Index >= 0 {
		return ca.Index < cb.Index
	}
	if ok, err := repo.Contains(a, b); err == nil && ok {
		return a != b
	}
	return ca.Time.After(cb.Time)
}

func appendNew(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}
