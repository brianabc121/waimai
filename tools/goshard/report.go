package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var errFailed = errors.New("tests failed")

// event is a line of go test -json (go doc test2json).
type event struct {
	Time        time.Time
	Action      string
	Package     string
	ImportPath  string
	Test        string
	Elapsed     float64
	Output      string
	FailedBuild string
}

// testRun is a top-level test with what it and its subtests wrote.
type testRun struct {
	pkg, name string
	out       strings.Builder
	result    string // pass, fail, skip; "" while it runs
	secs      float64
	began     time.Time
}

type pkgRun struct {
	name   string
	result string
	secs   float64
}

// report reads go test -json as it comes. It writes what go test without -v
// would: the output of each test that fails (with its subtests'), what the
// packages say and the compiler's errors, and a line now and then so a long
// run shows it is alive (still). At the end: the packages, the tests that failed or
// never finished, and the slowest.
type report struct {
	mu       sync.Mutex // line and still run side by side
	w        io.Writer
	tests    map[string]*testRun
	order    []*testRun
	pkgs     map[string]*pkgRun
	pkgOrder []string
	builds   []string // packages that did not build
	done     int
	failed   int
	start    time.Time // of the run, by this machine's clock
}

func newReport(w io.Writer) *report {
	return &report{w: w, tests: map[string]*testRun{}, pkgs: map[string]*pkgRun{}, start: time.Now()}
}

func (r *report) pkg(name string) *pkgRun {
	p := r.pkgs[name]
	if p == nil {
		p = &pkgRun{name: name}
		r.pkgs[name] = p
		r.pkgOrder = append(r.pkgOrder, name)
	}
	return p
}

// line takes one line of go test -json; one that is not JSON (go itself
// failing before a test ran) is written as it is.
func (r *report) line(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var e event
	if !strings.HasPrefix(s, "{") || json.Unmarshal([]byte(s), &e) != nil {
		fmt.Fprintln(r.w, s)
		return
	}
	switch e.Action {
	case "build-output":
		fmt.Fprint(r.w, e.Output)
		return
	case "build-fail":
		r.builds = append(r.builds, e.ImportPath)
		return
	}
	if e.Test == "" {
		switch e.Action {
		case "output":
			fmt.Fprint(r.w, e.Output)
		case "pass", "fail", "skip":
			p := r.pkg(e.Package)
			p.result, p.secs = e.Action, e.Elapsed
			if e.FailedBuild != "" {
				p.result = "build failed"
			}
		case "start":
			r.pkg(e.Package)
		}
		return
	}
	top, _, sub := strings.Cut(e.Test, "/")
	key := e.Package + " " + top
	t := r.tests[key]
	if t == nil {
		t = &testRun{pkg: e.Package, name: top, began: time.Now()}
		r.tests[key] = t
		r.order = append(r.order, t)
	}
	switch e.Action {
	case "output":
		t.out.WriteString(e.Output)
	case "pass", "fail", "skip":
		if sub {
			return
		}
		t.result, t.secs = e.Action, e.Elapsed
		r.done++
		if e.Action == "fail" {
			r.failed++
			fmt.Fprint(r.w, t.out.String())
		}
		if e.Action != "fail" {
			t.out.Reset() // only a failure's output is kept
		}
	}
}

// still writes that the run is alive, and what it is at: a test that hangs
// ends none after it, so a line written as tests end never came (review
// bea0966 B33-11).
func (r *report) still(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintf(r.w, "… %d tests done, %d failed, %s", r.done, r.failed, now.Sub(r.start).Round(time.Second))
	if un := r.unfinished(); len(un) > 0 {
		var names []string
		for _, t := range un[:min(len(un), 3)] {
			names = append(names, fmt.Sprintf("%s (%s)", t.name, now.Sub(t.began).Round(time.Second)))
		}
		fmt.Fprintf(r.w, "; now at %s", strings.Join(names, ", "))
	}
	fmt.Fprintln(r.w)
}

// every calls still each d until the returned function is called; once that
// returns, nothing more is written.
func (r *report) every(d time.Duration) (stop func()) {
	tick, done, gone := time.NewTicker(d), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(gone)
		for {
			select {
			case now := <-tick.C:
				r.still(now)
			case <-done:
				return
			}
		}
	}()
	return func() { tick.Stop(); close(done); <-gone }
}

// bad says whether anything failed, did not build or finish, or no
// package reported at all (go test itself failed).
func (r *report) bad() bool {
	if r.failed > 0 || len(r.builds) > 0 || len(r.unfinished()) > 0 || len(r.pkgOrder) == 0 {
		return true
	}
	for _, p := range r.pkgs {
		if p.result != "pass" && p.result != "skip" {
			return true
		}
	}
	return false
}

func (r *report) unfinished() []*testRun {
	var out []*testRun
	for _, t := range r.order {
		if t.result == "" {
			out = append(out, t)
		}
	}
	return out
}

func (r *report) slowest(n int) []*testRun {
	list := make([]*testRun, 0, len(r.order))
	for _, t := range r.order {
		if t.result != "" {
			list = append(list, t)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].secs > list[j].secs })
	if len(list) > n {
		list = list[:n]
	}
	return list
}

// finish writes the end of the log and, as Markdown, the job's summary.
func (r *report) finish(summary io.Writer, slowest int) {
	if un := r.unfinished(); len(un) > 0 {
		fmt.Fprintf(r.w, "\n=== %d tests never finished (the package timed out or crashed):\n", len(un))
		for _, t := range un {
			fmt.Fprintf(r.w, "--- %s %s\n%s", t.pkg, t.name, t.out.String())
		}
	}
	fmt.Fprintln(r.w, "\n=== packages")
	for _, name := range r.pkgOrder {
		p := r.pkgs[name]
		fmt.Fprintf(r.w, "%-14s %7.1fs  %s\n", orNone(p.result), p.secs, name)
	}
	for _, b := range r.builds {
		fmt.Fprintf(r.w, "build failed   %s\n", b)
	}
	var failed []*testRun
	for _, t := range r.order {
		if t.result == "fail" {
			failed = append(failed, t)
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(r.w, "\n=== %d tests failed (their output is above):\n", len(failed))
		for _, t := range failed {
			fmt.Fprintf(r.w, "%s %s\n", t.pkg, t.name)
		}
	}
	slow := r.slowest(slowest)
	if len(slow) > 0 {
		fmt.Fprintf(r.w, "\n=== the %d slowest of %d tests\n", len(slow), r.done)
		for _, t := range slow {
			fmt.Fprintf(r.w, "%7.1fs  %s %s\n", t.secs, t.pkg, t.name)
		}
	}

	if summary == nil {
		return
	}
	fmt.Fprintf(summary, "### Go tests: %d done, %d failed\n\n| package | result | seconds |\n|---|---|---:|\n", r.done, r.failed)
	for _, name := range r.pkgOrder {
		p := r.pkgs[name]
		fmt.Fprintf(summary, "| %s | %s | %.1f |\n", name, orNone(p.result), p.secs)
	}
	for _, b := range r.builds {
		fmt.Fprintf(summary, "| %s | build failed | |\n", b)
	}
	if len(failed) > 0 {
		fmt.Fprintln(summary, "\n**Failed**")
		fmt.Fprintln(summary)
		for _, t := range failed {
			fmt.Fprintf(summary, "- `%s` %s\n", t.name, t.pkg)
		}
	}
	if un := r.unfinished(); len(un) > 0 {
		fmt.Fprintln(summary, "\n**Never finished**")
		fmt.Fprintln(summary)
		for _, t := range un {
			fmt.Fprintf(summary, "- `%s` %s\n", t.name, t.pkg)
		}
	}
	if len(slow) > 0 {
		fmt.Fprintln(summary, "\n<details><summary>Slowest tests</summary>\n\n| test | seconds |\n|---|---:|")
		for _, t := range slow {
			fmt.Fprintf(summary, "| %s | %.1f |\n", t.name, t.secs)
		}
		fmt.Fprintln(summary, "\n</details>")
	}
	fmt.Fprintln(summary)
}

// writeTimes writes each top-level test: package, test, seconds, result.
func (r *report) writeTimes(w io.Writer) error {
	bw := bufio.NewWriter(w)
	for _, t := range r.order {
		fmt.Fprintf(bw, "%s\t%s\t%.2f\t%s\n", t.pkg, t.name, t.secs, orNone(t.result))
	}
	return bw.Flush()
}

func orNone(s string) string {
	if s == "" {
		return "unfinished"
	}
	return s
}

func reportCmd(args []string, in io.Reader, w io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	timesFile := fs.String("times", "", "write each test's seconds here (tab-separated)")
	slowest := fs.Int("slowest", 20, "how many of the slowest tests to list")
	if err := fs.Parse(args); err != nil {
		return err
	}
	r := newReport(w)
	stop := r.every(2 * time.Minute)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		r.line(sc.Text())
	}
	stop()
	if err := sc.Err(); err != nil {
		return err
	}
	var summary io.Writer
	if p := os.Getenv("GITHUB_STEP_SUMMARY"); p != "" {
		fh, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) // #nosec G703 -- the job's summary file GitHub Actions names for this step
		if err != nil {
			return err
		}
		defer fh.Close()
		summary = fh
	}
	r.finish(summary, *slowest)
	if *timesFile != "" {
		fh, err := os.Create(*timesFile)
		if err != nil {
			return err
		}
		if err := r.writeTimes(fh); err != nil {
			fh.Close()
			return err
		}
		if err := fh.Close(); err != nil {
			return err
		}
	}
	if r.bad() {
		return errFailed
	}
	return nil
}
