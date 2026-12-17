package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// a small config in the shape of docs/reviews/chunks.json
const testConfig = `{
  "scope": {
    "include": ["^internal/", "^web/src/"],
    "exclude": ["_test\\.go$", "\\.json$"]
  },
  "split_lines": 12000,
  "merge_up_to": 0,
  "whole_ratio": 0.5,
  "windows_per_chunk": {"medium": 0.08, "high": 0.13},
  "flags": {"full": "--max-findings all --include-nits --include-pre-existing", "new": "--max-findings all --include-nits"},
  "chunks": [
    {"code": "B01", "title": "金额", "level": "high", "money": true, "match": ["^internal/app/money\\.go$"]},
    {"code": "B19", "title": "聊天", "level": "medium", "match": ["^internal/app/chat[^/]*\\.go$"]},
    {"code": "B33", "title": "后端兜底", "level": "medium", "fallback": true, "match": ["^internal/"]},
    {"code": "F12", "title": "前端兜底", "level": "medium", "fallback": true, "match": ["^web/src/"]}
  ]
}`

type testRepo struct {
	t   *testing.T
	dir string
}

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	r := &testRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("docs/reviews/chunks.json", testConfig)
	return r
}

func (r *testRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *testRepo) write(path, body string) {
	r.t.Helper()
	full := filepath.Join(r.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// commit stages everything but docs/reviews/coverage (the ledger is read from
// the working tree) and returns the new commit.
func (r *testRepo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A", ".", ":!docs/reviews/coverage")
	r.git("commit", "-q", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func (r *testRepo) open() (*Repo, *Config, *Ledger) {
	r.t.Helper()
	repo, err := OpenRepo(r.dir, "HEAD")
	if err != nil {
		r.t.Fatal(err)
	}
	cfg, err := LoadConfig(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	led, err := LoadLedger(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	return repo, cfg, led
}

func (r *testRepo) scan() *ScanResult {
	r.t.Helper()
	repo, cfg, led := r.open()
	s, err := Scan(repo, cfg, led)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func (r *testRepo) review(rv *Review) {
	r.t.Helper()
	if err := writeJSON(filepath.Join(r.dir, coverageDir, rv.ID+".json"), rv); err != nil {
		r.t.Fatal(err)
	}
}

func lines(n int, word string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(word)
		b.WriteString(" ")
		b.WriteString(strings.Repeat("x", i))
		b.WriteString("\n")
	}
	return b.String()
}

func open(s *ScanResult) map[string]int {
	out := map[string]int{}
	for _, f := range s.Files {
		if f.Open() {
			out[f.Path] = f.Unreviewed
		}
	}
	return out
}

// The whole flow: a full review, then new pull requests, the "only new" plan,
// recording it, and nothing left afterwards.
func TestOnlyNewFlow(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(10, "money"))
	r.write("internal/app/chat.go", lines(10, "chat"))
	r.write("internal/app/money_test.go", lines(3, "test"))
	r.write("web/src/a.ts", lines(4, "page"))
	r.write("web/src/strings.json", "{}\n")
	c1 := r.commit("初版 (#1)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: c1, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Whole: []string{"internal/app/money.go"}},
		{Code: "B19", Level: "medium", Flags: "--max-findings all", Whole: []string{"internal/app/chat.go"}},
		{Code: "F12", Level: "medium", Flags: "--max-findings all", Whole: []string{"web/src/a.ts"}},
	}})

	if got := open(r.scan()); len(got) != 0 {
		t.Fatalf("right after a full review nothing is open, got %v", got)
	}

	r.write("internal/app/money.go", lines(10, "money")+"added one\nadded two\n")
	r.write("internal/app/news.go", lines(5, "news"))
	c2 := r.commit("加功能 (#2)")
	chat := strings.Replace(lines(10, "chat"), "chat xxx\n", "chat fixed\n", 1)
	r.write("internal/app/chat.go", chat)
	c3 := r.commit("审查修复 (#3)")
	r.write("web/src/a.ts", strings.Replace(lines(4, "page"), "page xx\n", "", 1))
	c4 := r.commit("只删了一行 (#4)")

	s := r.scan()
	want := map[string]int{"internal/app/money.go": 2, "internal/app/news.go": 5, "internal/app/chat.go": 1, "web/src/a.ts": 0}
	if got := open(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("open files = %v, want %v", got, want)
	}
	if got := s.ByPath["internal/app/money.go"].Commits; !reflect.DeepEqual(got, []string{c2}) {
		t.Errorf("money.go commits = %v, want only #2", got)
	}
	if got := s.ByPath["internal/app/chat.go"].Commits; !reflect.DeepEqual(got, []string{c3}) {
		t.Errorf("chat.go commits = %v, want only the fix #3 (fixes are not reviewed)", got)
	}
	if got := s.ByPath["web/src/a.ts"].Commits; !reflect.DeepEqual(got, []string{c4}) {
		t.Errorf("a.ts commits = %v, want the deletion #4", got)
	}
	if _, ok := s.ByPath["internal/app/money_test.go"]; ok {
		t.Error("tests are not product code")
	}

	repo, cfg, led := r.open()
	p, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "new", ID: "R2"})
	if err != nil {
		t.Fatal(err)
	}
	b01 := findCode(p.Chunks, "B01")
	if b01 == nil || len(b01.Whole) != 0 || len(b01.Diffs) != 1 || b01.Diffs[0].PR != 2 || b01.Flags != cfg.Flags.New {
		t.Fatalf("B01 = %+v, want money.go as #2's change", b01)
	}
	b33 := findCode(p.Chunks, "B33")
	if b33 == nil || !reflect.DeepEqual(b33.Whole, []string{"internal/app/news.go"}) {
		t.Fatalf("B33 = %+v, want the new file news.go whole", b33)
	}
	dir := t.TempDir()
	if err := WritePlan(repo, p, dir); err != nil {
		t.Fatal(err)
	}
	diff, _ := os.ReadFile(filepath.Join(dir, "B01.diff"))
	if !strings.Contains(string(diff), "#2 加功能") || !strings.Contains(string(diff), "+added two") || strings.Contains(string(diff), "chat") {
		t.Errorf("B01.diff should hold only #2's change to money.go:\n%s", diff)
	}
	txt, _ := os.ReadFile(filepath.Join(dir, "B33.txt"))
	if !strings.Contains(string(txt), "medium --max-findings all --include-nits {ROOT}/internal/app/news.go") {
		t.Errorf("B33.txt = %q", txt)
	}

	back, err := ReadPlan(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Record(r.dir, back, RecordOptions{Done: []string{"all"}, Finish: true}); err != nil {
		t.Fatal(err)
	}
	if got := open(r.scan()); len(got) != 0 {
		t.Fatalf("after recording R2 nothing is open, got %v", got)
	}
}

// A review that saw one pull request's change to a file does not cover the
// next pull request's change to the same file.
func TestDiffCoverageIsPerPullRequest(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(20, "money"))
	c1 := r.commit("初版 (#1)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: c1, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Whole: []string{"internal/app/money.go"}}}})
	r.write("internal/app/money.go", lines(20, "money")+"from ten\n")
	c10 := r.commit("功能 (#10)")
	r.write("internal/app/money.go", lines(20, "money")+"from ten\nfrom eleven\nand more\n")
	c11 := r.commit("修复 (#11)")
	r.review(&Review{ID: "R2", Mode: "pick", Status: "done", Base: c10, Chunks: []*Covered{
		{Code: "B01", Level: "high", Flags: "--max-findings all", Diffs: []DiffCov{{Commit: c10, PR: 10, Files: []string{"internal/app/money.go"}}}}}})

	f := r.scan().ByPath["internal/app/money.go"]
	if f.Unreviewed != 2 || !reflect.DeepEqual(f.Commits, []string{c11}) || f.ByCommit[c11] != 2 {
		t.Fatalf("money.go: unreviewed %d, commits %v; want #11's 2 lines only", f.Unreviewed, f.Commits)
	}
}

// Renaming a reviewed file does not make it new; a chunk that did not list
// every finding does not count.
func TestRenameAndIncomplete(t *testing.T) {
	r := newTestRepo(t)
	r.write("web/src/a.ts", lines(6, "page"))
	r.write("internal/app/chat.go", lines(6, "chat"))
	c1 := r.commit("初版 (#1)")
	r.review(&Review{ID: "R1", Mode: "full", Status: "done", Base: c1, Chunks: []*Covered{
		{Code: "F12", Level: "medium", Flags: "--max-findings all", Whole: []string{"web/src/a.ts"}},
		{Code: "B19", Level: "medium", Flags: "", Incomplete: true, Whole: []string{"internal/app/chat.go"}}}})
	r.git("mv", "web/src/a.ts", "web/src/b.ts")
	r.commit("改名 (#2)")

	got := open(r.scan())
	want := map[string]int{"internal/app/chat.go": 6}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("open = %v, want only the incomplete chunk's file", got)
	}
}

// A pick of pull requests: files they created whole, the rest as their changes.
func TestPickPullRequests(t *testing.T) {
	r := newTestRepo(t)
	r.write("internal/app/money.go", lines(10, "money"))
	r.commit("初版 (#1)")
	r.write("internal/app/money.go", lines(10, "money")+"more\n")
	r.write("internal/app/chat_new.go", lines(3, "chat"))
	c2 := r.commit("功能 (#2)")
	r.write("internal/app/money.go", lines(10, "money")+"more\nagain\n")
	r.commit("别的 (#3)")

	repo, cfg, led := r.open()
	p, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "pick", ID: "R1", PRs: "2"})
	if err != nil {
		t.Fatal(err)
	}
	if b01 := findCode(p.Chunks, "B01"); b01 == nil || len(b01.Diffs) != 1 || b01.Diffs[0].Commit != c2 {
		t.Fatalf("B01 = %+v, want #2's change", b01)
	}
	if b19 := findCode(p.Chunks, "B19"); b19 == nil || !reflect.DeepEqual(b19.Whole, []string{"internal/app/chat_new.go"}) {
		t.Fatalf("B19 = %+v, want the file #2 created, whole", b19)
	}
	if _, err := MakePlan(repo, cfg, led, PlanOptions{Mode: "pick", ID: "R1", PRs: "9"}); err == nil {
		t.Error("a pull request that is not on the branch should be refused")
	}
}

// Recording one usage window at a time, and a run without "list every finding".
func TestRecordInSteps(t *testing.T) {
	root := t.TempDir()
	p := &Plan{ID: "R5", Mode: "full", Base: "abc", Date: "2026-12-18", Tool: defaultTool, Chunks: []*PlanChunk{
		{Code: "B01", Level: "high", Passes: 2, Flags: "--max-findings all", Whole: []string{"a.go"}},
		{Code: "B02", Level: "high", Passes: 1, Flags: "--max-findings all", Whole: []string{"b.go"}},
		{Code: "B03", Level: "high", Passes: 1, Flags: "", Whole: []string{"c.go"}},
	}}
	_, rv, err := Record(root, p, RecordOptions{Done: []string{"B01"}})
	if err != nil || rv.Status != "running" || len(rv.Chunks) != 1 {
		t.Fatalf("first window: %+v %v", rv, err)
	}
	if _, _, err := Record(root, p, RecordOptions{Done: []string{"B02"}, Finish: true}); err == nil {
		t.Fatal("-finish with B03 not recorded should be refused")
	}
	_, rv, err = Record(root, p, RecordOptions{Done: []string{"B02", "B03"}, Finish: true})
	if err != nil || rv.Status != "done" || len(rv.Chunks) != 3 {
		t.Fatalf("second window: %+v %v", rv, err)
	}
	if !rv.Chunks[2].Incomplete || rv.Chunks[0].Incomplete {
		t.Errorf("only B03 (no --max-findings all) is incomplete: %+v", rv.Chunks)
	}
	if _, _, err := Record(root, p, RecordOptions{Done: []string{"B09"}}); err == nil {
		t.Error("a chunk that is not in the plan should be refused")
	}
	other := *p
	other.Base = "def"
	if _, _, err := Record(root, &other, RecordOptions{Done: []string{"all"}}); err == nil {
		t.Error("a plan of another base should not be recorded into R5")
	}
}

func TestMergeAndSplit(t *testing.T) {
	chunks := []*PlanChunk{
		{Code: "B01", Level: "high", Money: true, Lines: 900},
		{Code: "B02", Level: "high", Money: true, Lines: 900},
		{Code: "B17a", Level: "medium", Lines: 300},
		{Code: "B18", Level: "medium", Lines: 200},
		{Code: "B19", Level: "high", Lines: 100},
		{Code: "F01", Level: "medium", Lines: 100},
		{Code: "B20", Level: "medium", Lines: 2000},
	}
	var codes []string
	for _, pc := range mergeSmall(chunks, 1000) {
		codes = append(codes, pc.Code+":"+pc.Level)
	}
	want := []string{"B01:high", "B02:high", "B17a+B18+B19:high", "F01:medium", "B20:medium"}
	if !reflect.DeepEqual(codes, want) {
		t.Errorf("merged = %v, want %v", codes, want)
	}

	files := []*FileState{{Path: "a", Lines: 5000}, {Path: "b", Lines: 5000}, {Path: "c", Lines: 5000}, {Path: "d", Lines: 5000}, {Path: "e", Lines: 5000}}
	parts := splitFiles(files, 12000)
	if len(parts) != 3 {
		t.Fatalf("25,000 lines in parts of 12,000: %d parts", len(parts))
	}
	pcs := []*PlanChunk{{Title: "库存"}, {Title: "库存"}}
	nameParts(pcs, "B12a")
	if pcs[0].Code != "B12a1" || pcs[1].Code != "B12a2" || pcs[1].Title != "库存（2/2）" {
		t.Errorf("parts of B12a: %+v %+v", pcs[0], pcs[1])
	}
	pcs = []*PlanChunk{{Title: "x"}, {Title: "x"}}
	nameParts(pcs, "B01")
	if pcs[0].Code != "B01a" || pcs[1].Code != "B01b" {
		t.Errorf("parts of B01: %s %s", pcs[0].Code, pcs[1].Code)
	}
}

func TestParsePRs(t *testing.T) {
	got, err := parsePRs("#483-485, 497")
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]bool{483: true, 484: true, 485: true, 497: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parsePRs = %v", got)
	}
	if _, err := parsePRs("abc"); err == nil {
		t.Error("abc should be refused")
	}
}

// The repository's own rules: every kind of file lands where the design says.
func TestRepositoryChunks(t *testing.T) {
	b, err := os.ReadFile("../../" + configPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"internal/app/money.go":                   "B01",
		"internal/pricing/pricing.go":             "B01",
		"internal/app/order.go":                   "B02",
		"internal/app/wallet_check.go":            "B04",
		"internal/app/stock_count_live.go":        "B08",
		"internal/app/open_keys.go":               "B34",
		"internal/httpapi/open.go":                "B34",
		"internal/httpapi/platform_api.go":        "B34",
		"internal/app/dispatch_back.go":           "B35",
		"internal/orderno/orderno.go":             "B35",
		"internal/app/training_exam.go":           "B17a",
		"internal/app/training.go":                "B17b",
		"internal/addrtext/unit.go":               "B27",
		"internal/httpapi/addon.go":               "B30",
		"internal/httpapi/rider_chat.go":          "B31",
		"internal/httpapi/rota.go":                "B32",
		"internal/app/brand_new_module.go":        "B36",
		"tools/reviewscope/main.go":               "B33",
		"cmd/api/main.go":                         "B33",
		"web/src/views/CheckoutView.vue":          "F01",
		"web/src/views/stock/CountView.vue":       "F05a",
		"web/src/views/stock/StockTable.vue":      "F05b",
		"web/src/views/openapi/OpenApiView.vue":   "F13",
		"web/src/views/DispatchView.vue":          "F14",
		"web/src/views/admin/AdminOpenLimits.vue": "F13",
		"web/src/views/admin/MerchantEdit.vue":    "F07b",
		"web/src/router.ts":                       "F12",
		"internal/db/migrations/00100_x.sql":      "M1",
		"internal/db/migrations/00150_x.sql":      "M2",
		"internal/db/migrations/00299_x.sql":      "M3",
		"mobile/android/app/build.gradle":         "X1",
		"site/src/pages/index.astro":              "X1",
		"web/index.html":                          "X1",
		"internal/app/money_test.go":              "",
		"web/src/locales/zh.json":                 "",
		"web/src/styles.css":                      "",
		"docs/CODE_REVIEW_DESIGN.md":              "",
		"e2e/flow.cjs":                            "",
		"mobile/android/gradlew":                  "",
	}
	for path, want := range cases {
		got := ""
		if cfg.InScope(path) {
			if ch := cfg.ChunkOf(path); ch != nil {
				got = ch.Code
			} else {
				got = "(none)"
			}
		}
		if got != want {
			t.Errorf("%s: chunk %q, want %q", path, got, want)
		}
	}
}
