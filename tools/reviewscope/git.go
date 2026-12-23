package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// runGit runs git in dir and returns its output.
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Commit is one commit on the first-parent line of the branch; on main every
// pull request is squashed into one, so a commit is a pull request.
type Commit struct {
	SHA     string
	PR      int // 0 when the subject names none
	Subject string
	Time    time.Time
	Index   int // 0 is the newest
}

func (c *Commit) Label() string {
	if c.PR > 0 {
		return fmt.Sprintf("#%d", c.PR)
	}
	return c.SHA[:7]
}

// Repo is the repository at one commit (rev).
type Repo struct {
	Root    string
	Rev     string // full sha
	Commits []*Commit
	bySHA   map[string]*Commit

	ancestors map[string]map[string]bool // base -> every commit it contains
	changed   map[string]map[string]bool // base -> paths at rev that differ from base
	renames   map[string]map[string]string

	movesRead bool
	moves     []Rename            // every renaming on the first-parent line, newest first
	movesIn   map[string][]Rename // the same, by commit
	born      map[string][]int    // path -> the commits (Index) that made a file of that name, newest first
	touched   map[string]map[string]bool
}

// Rename is one renaming of a file by a commit on the first-parent line.
type Rename struct {
	Commit   string
	Old, New string
	Pure     bool // nothing in the file changed
}

var prRe = regexp.MustCompile(`\(#(\d+)\)\s*$`)

// OpenRepo reads the first-parent history of rev.
func OpenRepo(root, rev string) (*Repo, error) {
	sha, err := runGit(root, "rev-parse", "--verify", rev+"^{commit}")
	if err != nil {
		return nil, err
	}
	r := &Repo{Root: root, Rev: strings.TrimSpace(sha), bySHA: map[string]*Commit{},
		ancestors: map[string]map[string]bool{}, changed: map[string]map[string]bool{}, renames: map[string]map[string]string{}}
	out, err := runGit(root, "log", "--first-parent", "--format=%H%x09%ct%x09%s", r.Rev)
	if err != nil {
		return nil, err
	}
	for i, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		secs, _ := strconv.ParseInt(parts[1], 10, 64)
		c := &Commit{SHA: parts[0], Subject: parts[2], Time: time.Unix(secs, 0), Index: i}
		if m := prRe.FindStringSubmatch(parts[2]); m != nil {
			c.PR, _ = strconv.Atoi(m[1])
		}
		r.Commits = append(r.Commits, c)
		r.bySHA[c.SHA] = c
	}
	return r, nil
}

// Resolve turns a short or full sha into the full one.
func (r *Repo) Resolve(sha string) (string, error) {
	out, err := runGit(r.Root, "rev-parse", "--verify", sha+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Commit returns the first-parent commit, or nil for one that is not on it.
// CommitInfo keeps those too (Index -1): handed back here, a review whose
// base is off the line was "-1 commits ago" instead of an error (review
// 21f1e0c B33-6).
func (r *Repo) Commit(sha string) *Commit {
	if c := r.bySHA[sha]; c != nil && c.Index >= 0 {
		return c
	}
	return nil
}

// readMoves reads, once, every renaming and every new file of the
// first-parent line.
func (r *Repo) readMoves() error {
	if r.movesRead {
		return nil
	}
	out, err := runGit(r.Root, "log", "--first-parent", "--diff-merges=first-parent", "-M", "--diff-filter=AR",
		"--name-status", "-z", "--format=%x01%H", r.Rev)
	if err != nil {
		return err
	}
	r.movesIn, r.born = map[string][]Rename{}, map[string][]int{}
	for _, blob := range strings.Split(out, "\x01") {
		if len(blob) < 40 {
			continue
		}
		c := r.Commit(blob[:40])
		if c == nil {
			continue
		}
		f := strings.Split(blob[40:], "\x00")
		for i := 0; i < len(f); i++ {
			st := strings.TrimSpace(f[i])
			switch {
			case st == "A" && i+1 < len(f):
				r.born[f[i+1]] = append(r.born[f[i+1]], c.Index)
				i++
			case strings.HasPrefix(st, "R") && i+2 < len(f):
				mv := Rename{Commit: c.SHA, Old: f[i+1], New: f[i+2], Pure: st == "R100"}
				r.moves = append(r.moves, mv)
				r.movesIn[c.SHA] = append(r.movesIn[c.SHA], mv)
				i += 2
			}
		}
	}
	r.movesRead = true
	return nil
}

// Lineage is the renamings that gave the file at path its name, newest
// first: every one of them, however often it was renamed (a file reviewed
// whole and then only renamed twice was "not reviewed", the name in between
// known to nobody: review 21f1e0c B33-8). A name is followed back only as
// far as the commit that made the file: before it the name was another's.
func (r *Repo) Lineage(path string) ([]Rename, error) {
	if err := r.readMoves(); err != nil {
		return nil, err
	}
	var out []Rename
	cur, from := path, -1
	for _, mv := range r.moves {
		if mv.New != cur {
			continue
		}
		at := r.bySHA[mv.Commit].Index
		anew := false
		for _, i := range r.born[cur] {
			if i > from && i < at {
				anew = true
			}
		}
		if anew {
			break
		}
		out = append(out, mv)
		cur, from = mv.Old, at
	}
	return out, nil
}

// NameAt is what a file was called once commit sha was made: lin is its
// Lineage, path its name at rev.
func (r *Repo) NameAt(path string, lin []Rename, sha string) string {
	c := r.Commit(sha)
	if c == nil {
		return path
	}
	name := path
	for _, mv := range lin {
		if r.bySHA[mv.Commit].Index >= c.Index {
			break
		}
		name = mv.Old // renamed after sha
	}
	return name
}

// NameNow is what the file a commit knew as path is called at rev: "" when
// it is no longer there under any name.
func (r *Repo) NameNow(path string, c *Commit) (string, error) {
	if err := r.readMoves(); err != nil {
		return "", err
	}
	cur := path
	for i := len(r.moves) - 1; i >= 0; i-- {
		mv := r.moves[i]
		if r.bySHA[mv.Commit].Index < c.Index && mv.Old == cur {
			cur = mv.New
		}
	}
	lin, err := r.Lineage(cur)
	if err != nil {
		return "", err
	}
	if r.NameAt(cur, lin, c.SHA) != path {
		return "", nil // another file has the name now
	}
	return cur, nil
}

// OldNames are the names the paths had before commit sha renamed them.
func (r *Repo) OldNames(sha string, paths []string) []string {
	var out []string
	for _, mv := range r.movesIn[sha] {
		for _, p := range paths {
			if mv.New == p {
				out = append(out, mv.Old)
			}
		}
	}
	return out
}

// Touches says whether a commit changed the file then called path.
func (r *Repo) Touches(sha, path string) (bool, error) {
	set, ok := r.touched[sha]
	if !ok {
		list, err := r.TouchedBy(sha)
		if err != nil {
			return false, err
		}
		set = map[string]bool{}
		for _, p := range list {
			set[p] = true
		}
		if r.touched == nil {
			r.touched = map[string]map[string]bool{}
		}
		r.touched[sha] = set
	}
	return set[path], nil
}

// CommitInfo describes any commit, on the first-parent line or not.
func (r *Repo) CommitInfo(sha string) *Commit {
	if c := r.bySHA[sha]; c != nil {
		return c
	}
	c := &Commit{SHA: sha, Index: -1}
	if out, err := runGit(r.Root, "log", "-1", "--format=%ct%x09%s", sha); err == nil {
		parts := strings.SplitN(strings.TrimSpace(out), "\t", 2)
		if len(parts) == 2 {
			secs, _ := strconv.ParseInt(parts[0], 10, 64)
			c.Time = time.Unix(secs, 0)
			c.Subject = parts[1]
			if m := prRe.FindStringSubmatch(parts[1]); m != nil {
				c.PR, _ = strconv.Atoi(m[1])
			}
		}
	}
	r.bySHA[sha] = c
	return c
}

// Contains says whether base already had commit c.
func (r *Repo) Contains(base, c string) (bool, error) {
	set, ok := r.ancestors[base]
	if !ok {
		out, err := runGit(r.Root, "rev-list", base)
		if err != nil {
			return false, err
		}
		set = map[string]bool{}
		for _, s := range strings.Fields(out) {
			set[s] = true
		}
		r.ancestors[base] = set
	}
	return set[c], nil
}

// ChangedSince lists the paths at rev whose content differs from base
// (renamed files count as changed), and where base's paths went.
func (r *Repo) ChangedSince(base string) (map[string]bool, map[string]string, error) {
	if set, ok := r.changed[base]; ok {
		return set, r.renames[base], nil
	}
	out, err := runGit(r.Root, "diff", "--name-status", "-M", "-z", base, r.Rev)
	if err != nil {
		return nil, nil, err
	}
	set := map[string]bool{}
	ren := map[string]string{}
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		st := f[i]
		if st == "" {
			continue
		}
		switch st[0] {
		case 'R', 'C':
			if i+2 < len(f) {
				if st[0] == 'R' {
					ren[f[i+1]] = f[i+2]
				}
				set[f[i+2]] = true
			}
			i += 2
		case 'D':
			ren[f[i+1]] = ""
			i++
		default:
			if i+1 < len(f) {
				set[f[i+1]] = true
			}
			i++
		}
	}
	r.changed[base] = set
	r.renames[base] = ren
	return set, ren, nil
}

// Files lists every file at rev.
func (r *Repo) Files() ([]string, error) {
	out, err := runGit(r.Root, "ls-tree", "-r", "-z", "--name-only", r.Rev)
	if err != nil {
		return nil, err
	}
	var fs []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			fs = append(fs, f)
		}
	}
	return fs, nil
}

// BlameLine is how many lines of a file one commit wrote, under the path the
// file had in that commit.
type BlameLine struct {
	Commit string
	Path   string
	Lines  int
}

// Blame tells, for every line of path at rev, which commit wrote it
// (whitespace-only changes and moved lines go to the commit before).
func (r *Repo) Blame(path string) ([]BlameLine, int, error) {
	cmd := exec.Command("git", "-C", r.Root, "blame", "--line-porcelain", "-w", "-M", r.Rev, "--", path)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, 0, fmt.Errorf("git blame %s: %v: %s", path, err, strings.TrimSpace(errb.String()))
	}
	type key struct{ c, p string }
	counts := map[key]int{}
	var order []key
	var cur, file string
	total := 0
	sc := bufio.NewScanner(&out)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "\t"):
			k := key{cur, file}
			if _, ok := counts[k]; !ok {
				order = append(order, k)
			}
			counts[k]++
			total++
		case strings.HasPrefix(line, "filename "):
			file = strings.TrimPrefix(line, "filename ")
		case len(line) > 41 && line[40] == ' ' && isHex(line[:40]):
			cur = line[:40]
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	res := make([]BlameLine, 0, len(order))
	for _, k := range order {
		res = append(res, BlameLine{Commit: k.c, Path: k.p, Lines: counts[k]})
	}
	return res, total, nil
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Touching lists the first-parent commits after since (all of them when since
// is empty) up to rev that changed any of paths, oldest first.
func (r *Repo) Touching(since string, paths ...string) ([]string, error) {
	rng := r.Rev
	if since != "" {
		rng = since + ".." + r.Rev
	}
	out, err := runGit(r.Root, append([]string{"log", "--first-parent", "--reverse", "--format=%H", rng, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// Show is the patch one commit made to some paths.
func (r *Repo) Show(sha string, paths ...string) (string, error) {
	return runGit(r.Root, append([]string{"show", "--diff-merges=first-parent", "--format=", "--patch", "-M", sha, "--"}, paths...)...)
}

// Added lists the paths a commit created.
func (r *Repo) Added(sha string) (map[string]bool, error) {
	out, err := runGit(r.Root, "show", "--diff-merges=first-parent", "--format=", "--name-only", "--diff-filter=A", "-z", sha)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, f := range strings.Split(out, "\x00") {
		if f = strings.Trim(f, "\n"); f != "" {
			set[f] = true
		}
	}
	return set, nil
}

// TouchedBy lists the paths a commit changed (new paths of renames).
func (r *Repo) TouchedBy(sha string) ([]string, error) {
	out, err := runGit(r.Root, "show", "--diff-merges=first-parent", "--format=", "--name-only", "-M", "-z", sha)
	if err != nil {
		return nil, err
	}
	var fs []string
	for _, f := range strings.Split(out, "\x00") {
		if f = strings.Trim(f, "\n"); f != "" {
			fs = append(fs, f)
		}
	}
	return fs, nil
}

// LineCount counts the lines of a file at rev.
func (r *Repo) LineCount(path string) (int, error) {
	out, err := runGit(r.Root, "cat-file", "-p", r.Rev+":"+path)
	if err != nil {
		return 0, err
	}
	n := strings.Count(out, "\n")
	if out != "" && !strings.HasSuffix(out, "\n") {
		n++
	}
	return n, nil
}
