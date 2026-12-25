package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Code review R12 (main d70f746), B33: the ledger's own tool.

// B33-2: a review of another file that has a name this one once had says
// nothing of this one's change in the same commit.
func TestReviewR12B33AnotherFilesReview(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(30, "money"))
	c1 := r.commit("初版 (#1)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: c1, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Whole: []string{"internal/app/money.go"}}}})
	r.git("mv", "internal/app/money.go", "internal/app/chat_money.go")
	r.commit("改名 (#2)")
	r.write("internal/app/money.go", lines(12, "another"))
	r.commit("新的同名文件 (#3)")
	// #4 changes the new money.go, and takes lines out of the old one
	r.write("internal/app/money.go", lines(12, "another")+"one more line\n")
	r.write("internal/app/chat_money.go", lines(25, "money"))
	c4 := r.commit("两份都改 (#4)")
	r.review(&Review{ID: "R2", Mode: "new", Status: "done", Base: c4, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Whole: []string{"internal/app/money.go"},
			Diffs: []DiffCov{{Commit: c4, PR: 4, Files: []string{"internal/app/money.go"}}}}}})
	f := r.scan().ByPath["internal/app/chat_money.go"]
	if f == nil || !slices.Contains(f.Commits, c4) {
		t.Fatalf("chat_money.go = %+v, want #4 open: only money.go was reviewed in it", f)
	}
	// its own review closes it
	r.review(&Review{ID: "R3", Mode: "new", Status: "done", Base: c4, Chunks: []*Covered{
		{Code: "B19", Level: "medium", Flags: "--max-findings all",
			Diffs: []DiffCov{{Commit: c4, PR: 4, Files: []string{"internal/app/chat_money.go"}}}}}})
	if f = r.scan().ByPath["internal/app/chat_money.go"]; slices.Contains(f.Commits, c4) {
		t.Fatalf("#4 is still open once it was reviewed: %+v", f)
	}
}

// B33-3: a plan that cannot be made to its end leaves nothing that can be
// recorded: no plan.json that lists chunks without their files, and the
// plan that was there before as it was.
func TestReviewR12B33PlanCutShort(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(10, "money"))
	c1 := r.commit("初版 (#1)")
	r.write("internal/app/money.go", lines(11, "money"))
	c2 := r.commit("改一行 (#2)")
	repo, _, _ := r.open()
	bad := &Plan{ID: "R2", Mode: "new", Base: c2, Tool: defaultTool, Chunks: []*PlanChunk{
		{Code: "B01", Title: "钱", Level: "high", Passes: 1, Whole: []string{"internal/app/money.go"}},
		{Code: "B19", Title: "聊天", Level: "medium", Passes: 1, Diffs: []DiffCov{{Commit: c2, PR: 2, Files: []string{"internal/app/chat.go"}}}}}}
	dir := filepath.Join(t.TempDir(), "plan")
	if err := WritePlan(repo, bad, dir); err == nil {
		t.Fatal("a change with nothing to show was planned")
	}
	if _, err := ReadPlan(dir); err == nil {
		t.Fatal("a plan that was not made to its end can be recorded")
	}
	good := &Plan{ID: "R2", Mode: "new", Base: c1, Tool: defaultTool, Chunks: bad.Chunks[:1]}
	if err := WritePlan(repo, good, dir); err != nil {
		t.Fatal(err)
	}
	if err := WritePlan(repo, bad, dir); err == nil {
		t.Fatal("a change with nothing to show was planned")
	}
	if p, err := ReadPlan(dir); err != nil || len(p.Chunks) != 1 {
		t.Fatalf("the plan before: %+v %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "B01.txt")); err != nil {
		t.Fatalf("the plan before lost its files: %v", err)
	}
}

// B33-6: a file in no chunk is said once by the command that makes a plan,
// however many of the pull requests picked touch it, and not again by
// status, which lists it.
func TestReviewR12B33NoChunkIsSaidOnce(t *testing.T) {
	r := newTestRepo(t)
	r.write("docs/reviews/chunks.json", strings.Replace(testConfig, `"include": ["^internal/", "^web/src/"]`,
		`"include": ["^internal/", "^web/src/", "^cmd/"]`, 1))
	for i := range 3 {
		r.write("internal/app/money.go", lines(10+i, "money"))
		r.write("cmd/tool/main.go", lines(3+i, "odd"))
		r.commit([]string{"初版 (#1)", "改 (#2)", "再改 (#3)"}[i])
	}
	var said bytes.Buffer
	warn = &said
	t.Cleanup(func() { warn = os.Stderr })
	times := func() int { n := strings.Count(said.String(), "cmd/tool/main.go"); said.Reset(); return n }
	repo, cfg, led := r.open()
	for mode, o := range map[string]PlanOptions{"new": {Mode: "new", ID: "R2"}, "full": {Mode: "full", ID: "R2"},
		"pick": {Mode: "pick", ID: "R2", PRs: "1-3"}} {
		if _, err := MakePlan(repo, cfg, led, o); err != nil {
			t.Fatal(mode, err)
		}
		if n := times(); n != 1 {
			t.Errorf("%s: said %d times", mode, n)
		}
	}
	scan, err := Scan(repo, cfg, led)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := WriteStatus(io.Writer(&out), repo, cfg, led, scan, 10); err != nil {
		t.Fatal(err)
	}
	if n := times(); n != 0 || !strings.Contains(out.String(), "没有块") {
		t.Errorf("status said it %d times besides its own list:\n%s", n, out.String())
	}
}
