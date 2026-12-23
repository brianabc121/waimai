package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Code review R11 (main 21f1e0c), B33: the ledger's own tool.

// B33-1, B33-3: a change made to a file before it was renamed is shown under
// the name it had then. Asked for under today's name git showed nothing, the
// plan's diff was a heading with no patch, and recording it wrote the change
// down as reviewed; picked by its pull request, the plan was empty.
func TestReviewR11B33ChangeBeforeARename(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(10, "money"))
	c1 := r.commit("初版 (#1)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: c1, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Whole: []string{"internal/app/money.go"}}}})
	r.write("internal/app/money.go", lines(10, "money")+"one more line\n")
	c3 := r.commit("改一行 (#3)")
	r.git("mv", "internal/app/money.go", "internal/app/chat_money.go")
	r.commit("改名 (#4)")

	s := r.scan()
	f := s.ByPath["internal/app/chat_money.go"]
	if f == nil || !reflect.DeepEqual(f.Commits, []string{c3}) || f.NameIn(c3) != "internal/app/money.go" {
		t.Fatalf("the renamed file = %+v, want #3 open under the name it had then", f)
	}
	repo, cfg, led := r.open()
	p, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "new", ID: "R2"})
	if err != nil {
		t.Fatal(err)
	}
	b19 := findCode(p.Chunks, "B19")
	if b19 == nil || len(b19.Diffs) != 1 || !reflect.DeepEqual(b19.Diffs[0].Files, []string{"internal/app/money.go"}) {
		t.Fatalf("B19 = %+v, want #3's change to money.go as it was called then", b19)
	}
	dir := t.TempDir()
	if err := WritePlan(repo, p, dir); err != nil {
		t.Fatal(err)
	}
	diff, _ := os.ReadFile(filepath.Join(dir, "B19.diff"))
	if !strings.Contains(string(diff), "+one more line") {
		t.Fatalf("B19.diff does not show #3's change:\n%s", diff)
	}
	// the same change picked by its pull request
	pick, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "pick", ID: "R2", PRs: "3"})
	if err != nil {
		t.Fatal(err)
	}
	if pc := findCode(pick.Chunks, "B19"); pc == nil || len(pc.Diffs) != 1 || pc.Diffs[0].Commit != c3 ||
		!reflect.DeepEqual(pc.Diffs[0].Files, []string{"internal/app/money.go"}) {
		t.Fatalf("pick of #3 = %+v, want its change in the chunk the file is in now", pick.Chunks)
	}
	pdir := t.TempDir()
	if err := WritePlan(repo, pick, pdir); err != nil {
		t.Fatal(err)
	}
	if diff, _ := os.ReadFile(filepath.Join(pdir, "B19.diff")); !strings.Contains(string(diff), "+one more line") {
		t.Fatalf("the pick's B19.diff does not show #3's change:\n%s", diff)
	}
	// written down, nothing is left
	if _, _, err := Record(r.dir, p, RecordOptions{Done: []string{"all"}, Finish: true}); err != nil {
		t.Fatal(err)
	}
	if got := open(r.scan()); len(got) != 0 {
		t.Fatalf("after recording R2 nothing is open, got %v", got)
	}
}

// B33-1: a change the plan lists and cannot show is an error, not a diff with
// a heading and nothing under it.
func TestReviewR11B33NothingToShowIsAnError(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(4, "money"))
	c1 := r.commit("初版 (#1)")
	repo, _, _ := r.open()
	pc := &PlanChunk{Code: "B01", Diffs: []DiffCov{{Commit: c1, PR: 1, Files: []string{"internal/app/not_there.go"}}}}
	if _, err := chunkDiff(repo, pc); err == nil {
		t.Fatal("a commit that did not change the file was put in the diff with no patch")
	}
}

// B33-3: a pull request of which nothing can be reviewed (its file is gone)
// is said, and a pick that holds nothing at all is refused.
func TestReviewR11B33PickOfNothing(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(4, "money"))
	r.write("internal/app/old.go", lines(4, "old"))
	r.commit("初版 (#1)")
	r.write("internal/app/old.go", lines(5, "old"))
	r.commit("改旧文件 (#2)")
	r.git("rm", "-q", "internal/app/old.go")
	r.write("internal/app/money.go", lines(5, "money"))
	r.commit("删掉旧文件 (#3)")

	var said bytes.Buffer
	defer func(w *os.File) { warn = w }(os.Stderr)
	warn = &said
	repo, cfg, led := r.open()
	if _, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "pick", ID: "R1", PRs: "2"}); err == nil {
		t.Fatal("a pick with nothing in it made an empty plan")
	}
	if !strings.Contains(said.String(), "#2") {
		t.Errorf("nothing was said of #2: %q", said.String())
	}
	said.Reset()
	p, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "pick", ID: "R1", PRs: "2-3"})
	if err != nil || findCode(p.Chunks, "B01") == nil {
		t.Fatalf("#3's change to money.go should be planned: %+v %v", p, err)
	}
	if !strings.Contains(said.String(), "#2") || strings.Contains(said.String(), "#3") {
		t.Errorf("want a word of #2 only: %q", said.String())
	}
}

// B33-8, B33-15: a file reviewed whole and then only renamed stays reviewed,
// renamed twice too, and with a space in its name.
func TestReviewR11B33OnlyRenamed(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/chat.go", lines(40, "chat"))
	r.write("web/src/My View.vue", lines(30, "view"))
	c1 := r.commit("初版 (#1)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: c1, Chunks: []*Covered{
		{Code: "B19", Level: "medium", Flags: "--max-findings all", Whole: []string{"internal/app/chat.go"}},
		{Code: "F12", Level: "medium", Flags: "--max-findings all", Whole: []string{"web/src/My View.vue"}}}})
	r.git("mv", "internal/app/chat.go", "internal/app/chat_b.go")
	r.git("mv", "web/src/My View.vue", "web/src/My Page.vue")
	r.commit("改名 (#3)")
	r.git("mv", "internal/app/chat_b.go", "internal/app/chat_c.go")
	r.commit("再改名 (#4)")
	if got := open(r.scan()); len(got) != 0 {
		t.Fatalf("only renamed since the review, yet open: %v", got)
	}
	if got := argPath("{ROOT}/web/src/My Page.vue"); got != `"{ROOT}/web/src/My Page.vue"` {
		t.Errorf("a path with a space as one argument = %s", got)
	}
}

// B33-8: a name is the file's own only back to the commit that made it: the
// changes to another file that was called so before are not its.
func TestReviewR11B33ANameUsedBefore(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/chat.go", lines(40, "chat"))
	r.commit("初版 (#1)")
	r.write("internal/app/chat.go", lines(41, "chat"))
	r.commit("改旧的 (#2)")
	r.git("mv", "internal/app/chat.go", "internal/app/chat_old.go")
	r.commit("旧的改名 (#3)")
	r.write("internal/app/chat.go", lines(12, "another"))
	c4 := r.commit("新的同名文件 (#4)")
	r.review(&Review{ID: "R1", Mode: "pick", Status: "done", Base: c4, Chunks: []*Covered{
		{Code: "B19", Level: "medium", Flags: "--max-findings all", Whole: []string{"internal/app/chat.go"}}}})
	repo, _, _ := r.open()
	lin, err := repo.Lineage("internal/app/chat.go")
	if err != nil || len(lin) != 0 {
		t.Fatalf("the new chat.go was never renamed: %+v %v", lin, err)
	}
	lin, _ = repo.Lineage("internal/app/chat_old.go")
	if len(lin) != 1 || lin[0].Old != "internal/app/chat.go" {
		t.Fatalf("chat_old.go was chat.go: %+v", lin)
	}
	s := r.scan()
	if f := s.ByPath["internal/app/chat.go"]; f.Open() {
		t.Errorf("chat.go, reviewed whole at #4, is open: %+v", f)
	}
}

// B33-5: a file nobody reviewed that is in no chunk is said by the plan of
// what is new, as the full plan says it.
func TestReviewR11B33NoChunkIsSaid(t *testing.T) {
	r := newTestRepo(t)
	r.write("docs/reviews/chunks.json", strings.Replace(testConfig, `"include": ["^internal/", "^web/src/"]`,
		`"include": ["^internal/", "^web/src/", "^cmd/"]`, 1))
	r.write("cmd/tool/main.go", lines(5, "tool"))
	r.write("internal/app/money.go", lines(5, "money"))
	r.commit("初版 (#1)")
	var said bytes.Buffer
	defer func(w *os.File) { warn = w }(os.Stderr)
	warn = &said
	repo, cfg, led := r.open()
	p, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "new", ID: "R1"})
	if err != nil {
		t.Fatal(err)
	}
	if findCode(p.Chunks, "B01") == nil || !strings.Contains(said.String(), "cmd/tool/main.go is in no chunk") {
		t.Errorf("plan %+v, said %q: want cmd/tool/main.go named as in no chunk", p.Chunks, said.String())
	}
}

// B33-6: a commit off the first-parent line is not one of the line's, also
// once it was asked about: a review based on one is an error of prs, not
// "-1 commits since".
func TestReviewR11B33BaseOffTheLine(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(5, "money"))
	c1 := r.commit("初版 (#1)")
	r.git("checkout", "-q", "-b", "side")
	r.write("internal/app/money.go", lines(6, "money"))
	side := r.commit("旁支")
	r.git("checkout", "-q", "main")
	r.write("internal/app/money.go", lines(7, "money"))
	r.commit("主线 (#2)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: side, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Whole: []string{"internal/app/money.go"}}}})
	repo, cfg, led := r.open()
	if repo.Commit(c1) == nil {
		t.Fatal("the first commit is on the line")
	}
	if c := repo.CommitInfo(side); c == nil || c.Index != -1 {
		t.Fatalf("the side commit = %+v", c)
	}
	if repo.Commit(side) != nil {
		t.Fatal("a commit off the line was handed back as one of the line's")
	}
	scan, err := Scan(repo, cfg, led)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := WritePRs(&out, repo, led, scan, ""); err == nil {
		t.Fatalf("prs since a base off the line should be an error, said:\n%s", out.String())
	}
}

// B33-7: a full review still running is not "the last full review".
func TestReviewR11B33LastFullIsFinished(t *testing.T) {
	led := &Ledger{Reviews: []*Review{
		{ID: "R7", Mode: "full", Status: "done"},
		{ID: "R11", Mode: "new", Status: "done"},
		{ID: "R12", Mode: "full", Status: "running"},
	}}
	if got := led.LastFull(); got == nil || got.ID != "R7" {
		t.Fatalf("LastFull = %+v, want R7", got)
	}
}

// B33-9: no part of a split is larger than the limit when its files allow.
func TestReviewR11B33SplitKeepsTheLimit(t *testing.T) {
	for _, sizes := range [][]int{{7000, 7000, 7000}, {5000, 5000, 5000, 5000, 5000}, {11000, 2000, 11000, 2000}, {1000, 1000, 1000, 12000, 500}} {
		var files []*FileState
		total := 0
		for i, n := range sizes {
			files = append(files, &FileState{Path: string(rune('a' + i)), Lines: n})
			total += n
		}
		got := 0
		for _, part := range splitFiles(files, 12000) {
			n := 0
			for _, f := range part {
				n += f.Lines
				got += f.Lines
			}
			if n > 12000 {
				t.Errorf("%v: a part of %d lines, over the limit of 12000", sizes, n)
			}
		}
		if got != total {
			t.Errorf("%v: the parts hold %d lines of %d", sizes, got, total)
		}
	}
}

// B33-10: a plan written where another was leaves none of the other's files.
func TestReviewR11B33PlanWrittenAgain(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(5, "money"))
	r.write("web/src/a.ts", lines(5, "page"))
	c1 := r.commit("初版 (#1)")
	repo, _, _ := r.open()
	dir := t.TempDir()
	first := &Plan{ID: "R1", Mode: "pick", Base: c1, Chunks: []*PlanChunk{
		{Code: "B01", Level: "high", Passes: 1, Diffs: []DiffCov{{Commit: c1, PR: 1, Files: []string{"internal/app/money.go"}}}},
		{Code: "F12", Level: "medium", Passes: 1, Whole: []string{"web/src/a.ts"}}}}
	if err := WritePlan(repo, first, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := &Plan{ID: "R1", Mode: "pick", Base: c1, Chunks: []*PlanChunk{
		{Code: "B01", Level: "high", Passes: 1, Whole: []string{"internal/app/money.go"}}}}
	if err := WritePlan(repo, second, dir); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"B01.diff", "F12.txt"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s of the plan before is still there", gone)
		}
	}
	for _, kept := range []string{"B01.txt", "notes.txt", "plan.json"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s: %v", kept, err)
		}
	}
}

// B33-11, B33-12, B33-13: writing down.
func TestReviewR11B33Record(t *testing.T) {
	root := t.TempDir()
	p := &Plan{ID: "R5", Mode: "full", Base: "abc", Date: "2026-12-18", Tool: defaultTool, Chunks: []*PlanChunk{
		{Code: "B01", Level: "high", Passes: 1, Flags: "--max-findings all", Whole: []string{"a.go"}},
		{Code: "B02", Level: "high", Passes: 1, Flags: "--max-findings all", Whole: []string{"b.go"}},
	}}
	// "all" with a code beside it wrote that code down and nothing else
	if _, _, err := Record(root, p, RecordOptions{Done: []string{"all", "B02"}}); err == nil {
		t.Fatal("-done all,B02 should be refused")
	}
	if _, _, err := Record(root, p, RecordOptions{Done: []string{"B01"}}); err != nil {
		t.Fatal(err)
	}
	// a file that cannot be read is not "no file yet"
	defer func(f func(string) ([]byte, error)) { readFile = f }(readFile)
	broken := errors.New("input/output error")
	readFile = func(string) ([]byte, error) { return nil, broken }
	if _, _, err := Record(root, p, RecordOptions{Done: []string{"B02"}}); !errors.Is(err, broken) {
		t.Fatalf("a review that could not be read was begun again: %v", err)
	}
	readFile = os.ReadFile
	_, rv, err := Record(root, p, RecordOptions{Done: []string{"B02"}})
	if err != nil || len(rv.Chunks) != 2 {
		t.Fatalf("B01 written down before is gone: %+v %v", rv, err)
	}
	// -finish on its own, through the command
	dir := t.TempDir()
	if err := writeJSON(filepath.Join(dir, "plan.json"), p); err != nil {
		t.Fatal(err)
	}
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(3, "money"))
	r.commit("初版 (#1)")
	for _, code := range []string{"B01", "B02"} {
		if err := cmdRecord([]string{"-root", r.dir, "-plan", dir, "-done", code}); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmdRecord([]string{"-root", r.dir, "-plan", dir, "-finish"}); err != nil {
		t.Fatalf("-finish alone: %v", err)
	}
	led, err := LoadLedger(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := led.Find("R5"); got == nil || got.Status != "done" || len(got.Chunks) != 2 {
		t.Fatalf("R5 after -finish alone = %+v", got)
	}
	if err := cmdRecord([]string{"-root", r.dir, "-plan", dir}); err == nil {
		t.Error("record with nothing to write down should be refused")
	}
}

// B33-14: a range of pull requests has an end.
func TestReviewR11B33RangeOfPRs(t *testing.T) {
	if _, err := parsePRs("483-4930000000"); err == nil {
		t.Fatal("a range of billions of pull requests should be refused")
	}
	got, err := parsePRs("483-485,#497")
	if err != nil || !reflect.DeepEqual(got, map[int]bool{483: true, 484: true, 485: true, 497: true}) {
		t.Fatalf("parsePRs = %v %v", got, err)
	}
}
