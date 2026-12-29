package cicheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const root = "../.."

// maxJobs is how many jobs one run of CI may start, the matrices counted out
// (docs/CI_GUIDE.md §2): the account runs 20 at once.
const maxJobs = 14

// maxMinutes is the most a job may be given (CI1).
const maxMinutes = 60

type workflow struct {
	Concurrency struct {
		Group  string `yaml:"group"`
		Cancel string `yaml:"cancel-in-progress"`
	} `yaml:"concurrency"`
	Jobs map[string]job `yaml:"jobs"`
}

type job struct {
	Name     string         `yaml:"name"`
	Needs    any            `yaml:"needs"`
	Timeout  *int           `yaml:"timeout-minutes"`
	Services map[string]any `yaml:"services"`
	Strategy *struct {
		FailFast *bool          `yaml:"fail-fast"`
		Matrix   map[string]any `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []step `yaml:"steps"`
}

type step struct {
	Name string         `yaml:"name"`
	Uses string         `yaml:"uses"`
	Run  string         `yaml:"run"`
	If   string         `yaml:"if"`
	With map[string]any `yaml:"with"`
}

func (s step) label(i int) string {
	switch {
	case s.Name != "":
		return fmt.Sprintf("step %d (%s)", i+1, s.Name)
	case s.Uses != "":
		return fmt.Sprintf("step %d (%s)", i+1, s.Uses)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(s.Run), "\n")
	return fmt.Sprintf("step %d (%s)", i+1, first)
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func load(t *testing.T) workflow {
	t.Helper()
	var w workflow
	if err := yaml.Unmarshal([]byte(read(t, ".github/workflows/ci.yml")), &w); err != nil {
		t.Fatal(err)
	}
	if len(w.Jobs) == 0 {
		t.Fatal("ci.yml has no jobs")
	}
	return w
}

// matrixSize is how many jobs a job's matrix starts: the product of its
// lists, plus its include entries that add a job.
func matrixSize(j job) int {
	if j.Strategy == nil || len(j.Strategy.Matrix) == 0 {
		return 1
	}
	n := 1
	lists := 0
	for k, v := range j.Strategy.Matrix {
		if k == "include" || k == "exclude" {
			continue
		}
		if l, ok := v.([]any); ok {
			n *= len(l)
			lists++
		}
	}
	if lists == 0 {
		n = 0
	}
	if inc, ok := j.Strategy.Matrix["include"].([]any); ok && lists == 0 {
		n += len(inc)
	}
	if exc, ok := j.Strategy.Matrix["exclude"].([]any); ok {
		n -= len(exc)
	}
	return n
}

func matrixList(t *testing.T, j job, key string) []any {
	t.Helper()
	if j.Strategy == nil {
		t.Fatalf("no matrix %s", key)
	}
	l, ok := j.Strategy.Matrix[key].([]any)
	if !ok {
		t.Fatalf("matrix %s is not a list", key)
	}
	return l
}

// CI1: every job has a time limit, at most 60 minutes.
func TestCI1TimeLimit(t *testing.T) {
	for id, j := range load(t).Jobs {
		if j.Timeout == nil {
			t.Errorf("job %s has no timeout-minutes (docs/CI_GUIDE.md CI1)", id)
		} else if *j.Timeout > maxMinutes || *j.Timeout < 1 {
			t.Errorf("job %s: timeout-minutes %d, at most %d (CI1)", id, *j.Timeout, maxMinutes)
		}
	}
}

// CI2: no job waits for another: each would queue again.
func TestCI2NoNeeds(t *testing.T) {
	for id, j := range load(t).Jobs {
		if j.Needs != nil {
			t.Errorf("job %s needs %v: a job that waits queues again; put the check in the job itself (CI2)", id, j.Needs)
		}
	}
}

// CI3: a matrix does not stop the others when one fails, and its jobs are
// named by their value.
func TestCI3Matrix(t *testing.T) {
	for id, j := range load(t).Jobs {
		if j.Strategy == nil || len(j.Strategy.Matrix) == 0 {
			continue
		}
		if j.Strategy.FailFast == nil || *j.Strategy.FailFast {
			t.Errorf("job %s: a matrix needs fail-fast: false (CI3)", id)
		}
		if !strings.Contains(j.Name, "${{ matrix.") {
			t.Errorf("job %s: name %q does not say which of the matrix it is (CI3)", id, j.Name)
		}
	}
}

// CI4: a job that tests code (it has a database) skips its steps for a pull
// request of documents alone.
func TestCI4DocsOnly(t *testing.T) {
	if _, err := os.Stat(filepath.Join(root, "e2e/ci-changed.sh")); err != nil {
		t.Fatal(err)
	}
	for id, j := range load(t).Jobs {
		if len(j.Services) == 0 {
			continue
		}
		if len(j.Steps) < 2 {
			t.Errorf("job %s: too few steps", id)
			continue
		}
		first := j.Steps[0]
		if !strings.HasPrefix(first.Uses, "actions/checkout@") || fmt.Sprint(first.With["fetch-depth"]) != "2" {
			t.Errorf("job %s: the first step checks out with fetch-depth: 2 (CI4)", id)
		}
		if !strings.Contains(j.Steps[1].Run, "e2e/ci-changed.sh") {
			t.Errorf("job %s: the second step runs bash e2e/ci-changed.sh (CI4)", id)
		}
		for i, s := range j.Steps[2:] {
			cond := s.If
			if strings.Contains(cond, "env.CODE == 'true'") || strings.Contains(cond, "failure()") || strings.Contains(cond, "always()") {
				continue
			}
			t.Errorf("job %s, %s: its if: has no env.CODE == 'true' (CI4)", id, s.label(i+2))
		}
	}
}

// CI5: what a matrix uploads is named by its value (or only one of them
// makes it), and is kept for a set time.
func TestCI5Artifacts(t *testing.T) {
	for id, j := range load(t).Jobs {
		matrix := j.Strategy != nil && len(j.Strategy.Matrix) > 0
		for i, s := range j.Steps {
			if !strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
				continue
			}
			if s.With["retention-days"] == nil {
				t.Errorf("job %s, %s: no retention-days (CI5)", id, s.label(i))
			}
			name := fmt.Sprint(s.With["name"])
			if matrix && !strings.Contains(name, "${{ matrix.") && !strings.Contains(s.If, "hashFiles(") {
				t.Errorf("job %s, %s: artifact %q has no matrix value in its name (CI5)", id, s.label(i), name)
			}
		}
	}
}

var (
	goInstall  = regexp.MustCompile(`go install\s+(\S+)`)
	npmInstall = regexp.MustCompile(`npm (?:install|i)\s+([^&|;\n]+)`)
	pinned     = regexp.MustCompile(`@v?\d`)
)

// CI6: the tools CI installs have a set version.
func TestCI6Pinned(t *testing.T) {
	for id, j := range load(t).Jobs {
		for i, s := range j.Steps {
			if strings.Contains(s.Run, "@latest") {
				t.Errorf("job %s, %s: @latest (CI6)", id, s.label(i))
			}
			for _, m := range goInstall.FindAllStringSubmatch(s.Run, -1) {
				if !pinned.MatchString(m[1]) && !strings.Contains(m[1], "$") {
					t.Errorf("job %s, %s: go install %s has no version (CI6)", id, s.label(i), m[1])
				}
			}
			for _, m := range npmInstall.FindAllStringSubmatch(s.Run, -1) {
				for _, arg := range strings.Fields(m[1]) {
					if strings.HasPrefix(arg, "-") {
						continue
					}
					if !pinned.MatchString(arg) {
						t.Errorf("job %s, %s: npm install %s has no version (CI6)", id, s.label(i), arg)
					}
				}
			}
		}
	}
}

// CI7: the runs of a pull request stop the one before; main runs one at a
// time; the scheduled runs each on their own.
func TestCI7Concurrency(t *testing.T) {
	w := load(t)
	g := w.Concurrency.Group
	for _, want := range []string{"ci-pr-", "github.event.pull_request.number", "'ci-main'", "github.event_name == 'push'", "ci-run-", "github.run_id"} {
		if !strings.Contains(g, want) {
			t.Errorf("concurrency group %q has no %s (CI7)", g, want)
		}
	}
	if w.Concurrency.Cancel != "${{ github.event_name == 'pull_request' }}" {
		t.Errorf("cancel-in-progress %q: only a pull request's runs are stopped (CI7)", w.Concurrency.Cancel)
	}
}

// CI8: the e2e groups of ci.txt are the e2e matrix's, the parts of
// goshard the backend matrix's.
func TestCI8Groups(t *testing.T) {
	w := load(t)
	e2e, ok := w.Jobs["e2e-group"]
	if !ok {
		t.Fatal("no job e2e-group")
	}
	groups := matrixList(t, e2e, "group")
	in := regexp.MustCompile(`(?m)^\[(\d+)\]$`).FindAllStringSubmatch(read(t, "e2e/ci.txt"), -1)
	if len(in) != len(groups) {
		t.Errorf("e2e/ci.txt has %d groups, the e2e matrix %d (CI8)", len(in), len(groups))
	}
	for i, m := range in {
		if i < len(groups) && m[1] != fmt.Sprint(groups[i]) {
			t.Errorf("e2e/ci.txt group %d is [%s], the matrix says %v (CI8)", i+1, m[1], groups[i])
		}
	}

	back, ok := w.Jobs["backend"]
	if !ok {
		t.Fatal("no job backend")
	}
	shards := matrixList(t, back, "shard")
	sh := read(t, "tools/goshard/shard.sh")
	parts := regexp.MustCompile(`-parts (\d+)`).FindStringSubmatch(sh)
	if parts == nil || parts[1] != fmt.Sprint(len(shards)) {
		t.Errorf("tools/goshard/shard.sh cuts %v parts, the backend matrix has %d (CI8)", parts, len(shards))
	}
	for _, s := range shards {
		if !regexp.MustCompile(`(?m)^\s*` + fmt.Sprint(s) + `\) `).MatchString(sh) {
			t.Errorf("tools/goshard/shard.sh has no part %v (CI8)", s)
		}
	}
}

// CI9: one run starts at most maxJobs jobs.
func TestCI9JobCount(t *testing.T) {
	n := 0
	var each []string
	for id, j := range load(t).Jobs {
		k := matrixSize(j)
		n += k
		each = append(each, fmt.Sprintf("%s %d", id, k))
	}
	if n > maxJobs {
		t.Errorf("one run starts %d jobs (%s), at most %d: ask brian first (docs/CI_GUIDE.md §2, CI9)", n, strings.Join(each, ", "), maxJobs)
	}
	t.Logf("one run starts %d jobs", n)
}

// CI10: system packages through e2e/ci-apt.sh, which gives up on a slow
// mirror and tries again.
func TestCI10Apt(t *testing.T) {
	for id, j := range load(t).Jobs {
		for i, s := range j.Steps {
			if regexp.MustCompile(`\bapt(-get)?\s+(install|update)`).MatchString(s.Run) {
				t.Errorf("job %s, %s: apt directly, use bash e2e/ci-apt.sh (CI10)", id, s.label(i))
			}
		}
	}
}

// The rules of the guide's section 3 are the ones tested here.
func TestGuideNamesTheRules(t *testing.T) {
	guide := read(t, "docs/CI_GUIDE.md")
	for i := 1; i <= 10; i++ {
		if !strings.Contains(guide, fmt.Sprintf("| CI%d |", i)) {
			t.Errorf("docs/CI_GUIDE.md has no rule CI%d", i)
		}
	}
	if strings.Contains(guide, "| CI11 |") {
		t.Error("docs/CI_GUIDE.md has a rule CI11 with no test here")
	}
	if !strings.Contains(guide, fmt.Sprintf("最多 %d 个任务", maxJobs)) {
		t.Errorf("docs/CI_GUIDE.md does not say at most %d jobs", maxJobs)
	}
}

// e2e/ci-changed.sh: a pull request of documents has nothing to test, but
// for the one the check above reads (review bea0966 B33-7).
func TestDocumentsATestReads(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	script, err := filepath.Abs(filepath.Join(root, "e2e/ci-changed.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for want, files := range map[string][]string{
		"CODE=false": {"docs/README.md", "docs/design/x.svg", "README.md"},
		"CODE=true":  {"docs/README.md", "docs/CI_GUIDE.md"},
		"CODE=true ": {"docs/README.md", "internal/app/x.go"},
	} {
		dir := t.TempDir()
		run := func(name string, args ...string) string {
			t.Helper()
			cmd := exec.Command(name, args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GITHUB_EVENT_NAME=pull_request", "GITHUB_ENV="+filepath.Join(dir, "env"),
				"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s %v: %v\n%s", name, args, err, out)
			}
			return string(out)
		}
		run("git", "init", "-q")
		run("git", "commit", "-q", "--allow-empty", "-m", "base")
		for _, f := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			run("git", "add", f)
		}
		run("git", "commit", "-q", "-m", "change")
		if out := run("bash", script); !strings.Contains(out, "\n"+strings.TrimSpace(want)+"\n") {
			t.Errorf("%v: want %s, got\n%s", files, want, out)
		}
	}
}
