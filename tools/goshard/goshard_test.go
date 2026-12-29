package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// What go test runs is what is listed: tests, fuzz targets and examples,
// not TestMain, helpers, methods or a name like Testify.
func TestListTests(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"b_test.go": `package p
import (
	"testing"
	tt "testing"
)
func TestMain(m *testing.M) {}
func TestB1(t *testing.T) {}
func Testify(t *testing.T) {}
func TestB2(x *tt.T) {}
func helper(t *testing.T) {}
type s struct{}
func (s) TestMethod(t *testing.T) {}
func TestNoArg() {}
func BenchmarkB(b *testing.B) {}
func FuzzB(f *testing.F) {}
func ExampleB() {}
func Test(t *testing.T) {}
func Test_under(t *testing.T) {}
`,
		"a_test.go": `package p
import "testing"
func TestA(t *testing.T) {}
`,
		"c_test.go": `//go:build race
package p
import "testing"
func TestA(t *testing.T) {}
func TestC(t *testing.T) {}
`,
		"x.go": `package p
func TestNotATestFile() {}
`,
	})
	files, err := listTests(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.name+":"+strings.Join(f.tests, ","))
	}
	want := "a_test.go:TestA b_test.go:TestB1,TestB2,FuzzB,ExampleB,Test,Test_under c_test.go:TestC"
	if strings.Join(got, " ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
}

func files(counts ...int) []testFile {
	var out []testFile
	n := 0
	for i, c := range counts {
		f := testFile{name: fmt.Sprintf("f%02d_test.go", i)}
		for j := 0; j < c; j++ {
			n++
			f.tests = append(f.tests, fmt.Sprintf("Test%d", n))
		}
		out = append(out, f)
	}
	return out
}

// Every test is in exactly one part, the parts keep the files' order, and
// each holds about its share.
func TestSplit(t *testing.T) {
	one := func(string) float64 { return 1 }
	cases := []struct {
		counts []int
		shares []float64
		want   string // tests a part
	}{
		{[]int{10, 10, 10}, []float64{1, 1, 1}, "10 10 10"},
		{[]int{5, 5, 5, 5, 5, 5}, []float64{1, 1, 1}, "10 10 10"},
		{[]int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, []float64{1, 1}, "5 5"},
		{[]int{9, 1, 1, 1, 1, 1, 1, 1, 1, 1}, []float64{1, 1}, "9 9"},
		{[]int{2, 2, 2, 2, 2, 2, 2, 2, 2, 2}, []float64{2, 1, 1}, "10 6 4"},
		{[]int{30}, []float64{1, 1, 1}, "0 30 0"},
		{[]int{}, []float64{1, 1}, "0 0"},
		{[]int{4, 4}, []float64{1, 1, 1, 1}, "4 0 4 0"},
	}
	for _, c := range cases {
		fs := files(c.counts...)
		parts := split(fs, c.shares, one)
		var sizes []string
		var all []string
		for _, p := range parts {
			n := 0
			for _, f := range p {
				n += len(f.tests)
				all = append(all, f.tests...)
			}
			sizes = append(sizes, fmt.Sprint(n))
		}
		if got := strings.Join(sizes, " "); got != c.want {
			t.Errorf("%v by %v: %s, want %s", c.counts, c.shares, got, c.want)
		}
		var every []string
		for _, f := range fs {
			every = append(every, f.tests...)
		}
		if strings.Join(all, ",") != strings.Join(every, ",") {
			t.Errorf("%v: the parts are not every test once in order: %v", c.counts, all)
		}
	}
}

// A test's weight is its seconds; a new one weighs the mean.
func TestSplitByTimes(t *testing.T) {
	fs := files(1, 1, 1, 1)
	w := weigher(map[string]float64{"Test1": 30, "Test2": 10, "Test3": 10})
	parts := split(fs, []float64{1, 1}, w)
	if len(parts[0]) != 1 || len(parts[1]) != 3 {
		t.Fatalf("parts: %v", parts)
	}
	times, err := readTimes(strings.NewReader("p\tTestA\t1.50\tpass\np\tTestA/sub\t1.00\tpass\np\tTestB\tx\tpass\nshort\n"), "p")
	if err != nil || len(times) != 1 || times["TestA"] != 1.5 {
		t.Fatalf("times: %v %v", times, err)
	}
	// the other packages of the same jobs are not this one's: a test of the
	// same name is not added to it, and their quick ones do not make a new
	// test look like nothing (review bea0966 B33-12)
	all := "m/internal/app\tTestA\t20.00\tpass\nm/internal/app\tTestB\t40.00\tpass\nm/internal/httpapi\tTestA\t7.00\tpass\nm/internal/pricing\tTestC\t0.01\tpass\nm/internal/zapp\tTestD\t0.01\tpass\n"
	for _, dir := range []string{"./internal/app", "internal/app/"} {
		times, err = readTimes(strings.NewReader(all), dir)
		if err != nil || len(times) != 2 || times["TestA"] != 20 || times["TestB"] != 40 {
			t.Fatalf("times of %s: %v %v", dir, times, err)
		}
	}
	if w := weigher(times)("TestNew"); w != 30 {
		t.Fatalf("a new test weighs %v, not the mean of the package's", w)
	}
}

// The pattern matches the part's tests and no other.
func TestPattern(t *testing.T) {
	re := regexp.MustCompile(pattern(files(2, 1)))
	for name, want := range map[string]bool{"Test1": true, "Test3": true, "Test10": false, "Test4": false, "XTest1": false} {
		if re.MatchString(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	if p := pattern(nil); p != "^$" {
		t.Fatalf("no tests: %s", p)
	}
}

func TestRunCmd(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"a_test.go": "package p\nimport \"testing\"\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n",
		"b_test.go": "package p\nimport \"testing\"\nfunc TestC(t *testing.T) {}\nfunc TestD(t *testing.T) {}\n",
	})
	for k, want := range []string{"^(TestA|TestB)$\n", "^(TestC|TestD)$\n"} {
		var out bytes.Buffer
		if err := runCmd([]string{"-parts", "2", "-part", fmt.Sprint(k + 1), dir}, &out); err != nil || out.String() != want {
			t.Fatalf("part %d: %q %v", k+1, out.String(), err)
		}
	}
	// the checks at the end go in every part
	dir2 := writeFiles(t, map[string]string{
		"a_test.go":      "package p\nimport \"testing\"\nfunc TestA(t *testing.T) {}\n",
		"b_test.go":      "package p\nimport \"testing\"\nfunc TestB(t *testing.T) {}\n",
		"zz_all_test.go": "package p\nimport \"testing\"\nfunc TestAll(t *testing.T) {}\n",
	})
	for k, want := range []string{"^(TestA|TestAll)$\n", "^(TestB|TestAll)$\n"} {
		var out bytes.Buffer
		if err := runCmd([]string{"-parts", "2", "-part", fmt.Sprint(k + 1), "-every", "zz_*_test.go", dir2}, &out); err != nil || out.String() != want {
			t.Fatalf("part %d with -every: %q %v", k+1, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := runCmd([]string{"-parts", "2", "-part", "1", "-every", "a_*", dir2}, &out); err == nil {
		t.Fatal("checks that go test runs first")
	}
	if err := runCmd([]string{"-parts", "2", "-part", "1", "-shares", "1", dir}, &out); err == nil {
		t.Fatal("one share for two parts")
	}
	if err := runCmd([]string{"-parts", "2", "-part", "3", dir}, &out); err == nil {
		t.Fatal("part 3 of 2")
	}
}

const sample = `{"Action":"start","Package":"p"}
{"Time":"2026-12-28T10:00:00Z","Action":"run","Package":"p","Test":"TestOK"}
{"Time":"2026-12-28T10:00:00Z","Action":"output","Package":"p","Test":"TestOK","Output":"=== RUN   TestOK\n"}
{"Time":"2026-12-28T10:00:00Z","Action":"output","Package":"p","Test":"TestOK","Output":"quiet\n"}
{"Time":"2026-12-28T10:00:01Z","Action":"pass","Package":"p","Test":"TestOK","Elapsed":1.5}
{"Time":"2026-12-28T10:00:01Z","Action":"run","Package":"p","Test":"TestBad"}
{"Time":"2026-12-28T10:00:01Z","Action":"output","Package":"p","Test":"TestBad","Output":"=== RUN   TestBad\n"}
{"Time":"2026-12-28T10:00:01Z","Action":"run","Package":"p","Test":"TestBad/sub"}
{"Time":"2026-12-28T10:00:01Z","Action":"output","Package":"p","Test":"TestBad/sub","Output":"    bad_test.go:9: want 2, got 3\n"}
{"Time":"2026-12-28T10:00:01Z","Action":"fail","Package":"p","Test":"TestBad/sub","Elapsed":0.1}
{"Time":"2026-12-28T10:03:02Z","Action":"output","Package":"p","Test":"TestBad","Output":"--- FAIL: TestBad (181.00s)\n"}
{"Time":"2026-12-28T10:03:02Z","Action":"fail","Package":"p","Test":"TestBad","Elapsed":181}
{"Time":"2026-12-28T10:03:02Z","Action":"run","Package":"p","Test":"TestHang"}
{"Time":"2026-12-28T10:03:02Z","Action":"output","Package":"p","Test":"TestHang","Output":"panic: test timed out after 30m0s\n"}
{"Time":"2026-12-28T10:03:03Z","Action":"output","Package":"p","Output":"FAIL\tp\t183.0s\n"}
{"Time":"2026-12-28T10:03:03Z","Action":"fail","Package":"p","Elapsed":183}
{"ImportPath":"q [q.test]","Action":"build-output","Output":"q/x_test.go:3:1: syntax error\n"}
{"ImportPath":"q [q.test]","Action":"build-fail"}
not json at all
`

func TestReport(t *testing.T) {
	var out, sum, times bytes.Buffer
	r := newReport(&out)
	r.start = time.Now()
	for _, l := range strings.Split(strings.TrimSpace(sample), "\n") {
		r.line(l)
	}
	// alive, and at what: one that hangs ends no test after it (review bea0966 B33-11)
	r.still(r.start.Add(5*time.Minute + 2*time.Second))
	r.finish(&sum, 5)
	if err := r.writeTimes(&times); err != nil {
		t.Fatal(err)
	}
	log := out.String()
	for _, want := range []string{
		"=== RUN   TestBad\n    bad_test.go:9: want 2, got 3\n--- FAIL: TestBad (181.00s)\n",
		"… 2 tests done, 1 failed, 5m2s; now at TestHang (5m2s)\n",
		"q/x_test.go:3:1: syntax error\n",
		"not json at all\n",
		"FAIL\tp\t183.0s\n",
		"tests never finished",
		"--- p TestHang\npanic: test timed out after 30m0s\n",
		"build failed   q [q.test]",
		"\n=== 1 tests failed (their output is above):\np TestBad\n",
		"  181.0s  p TestBad\n    1.5s  p TestOK\n",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log has no %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "quiet") {
		t.Errorf("a passing test's output is in the log:\n%s", log)
	}
	if !r.bad() {
		t.Error("not bad")
	}
	for _, want := range []string{"| p | fail | 183.0 |", "- `TestBad` p", "- `TestHang` p", "| TestBad | 181.0 |"} {
		if !strings.Contains(sum.String(), want) {
			t.Errorf("the summary has no %q:\n%s", want, sum.String())
		}
	}
	if times.String() != "p\tTestOK\t1.50\tpass\np\tTestBad\t181.00\tfail\np\tTestHang\t0.00\tunfinished\n" {
		t.Errorf("times:\n%s", times.String())
	}

	good := newReport(&bytes.Buffer{})
	good.line(`{"Action":"pass","Package":"p","Test":"TestOK"}`)
	good.line(`{"Action":"pass","Package":"p"}`)
	if good.bad() {
		t.Error("a run that passed is bad")
	}
	none := newReport(&bytes.Buffer{})
	none.line("go: unknown flag -racy")
	if !none.bad() {
		t.Error("a run with no package is not bad")
	}
}

// The line comes by the clock, with no test ending, and nothing is written
// once it is stopped.
func TestReportEvery(t *testing.T) {
	pr, pw := io.Pipe()
	r := newReport(pw)
	r.line(`{"Action":"run","Package":"p","Test":"TestHang"}`)
	stop := r.every(10 * time.Millisecond)
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil || !strings.Contains(line, "0 tests done, 0 failed") || !strings.Contains(line, "now at TestHang") {
		t.Fatalf("%q %v", line, err)
	}
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	stop()
	pw.Close()
}

// Job 2 runs the small packages (internal/pricing among them): go list
// failing for a moment, or answering with a part, is not a job that passed
// without them (review bea0966 B33-4).
func TestShardKeepsTheSmallPackages(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	for name, c := range map[string]struct {
		list string
		ran  bool
	}{
		"go list fails":        {"echo m/internal/app; echo m/internal/db; exit 1", false},
		"go list says nothing": {"exit 0", false},
		"every package":        {"printf '%s\\n' m/internal/app m/internal/httpapi m/internal/db m/internal/pricing", true},
	} {
		dir := t.TempDir()
		ran := filepath.Join(dir, "ran")
		// stands in for go, and for goshard, which it "builds"
		fake := "#!/bin/bash\ncase \"$1 $2\" in\n'list -m') echo m;;\n'list ./...') " + c.list + ";;\n" +
			"'build -o') printf '#!/bin/bash\\n[ \"$1\" = report ] && cat\\nexit 0\\n' > \"$3\"; chmod +x \"$3\";;\n" +
			"test*) echo \"$@\" >> " + ran + ";;\nesac\n"
		if err := os.WriteFile(filepath.Join(dir, "go"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bash, "shard.sh", "2")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "RUNNER_TEMP="+dir)
		out, err := cmd.CombinedOutput()
		got, _ := os.ReadFile(ran)
		if c.ran != (err == nil) || c.ran != strings.Contains(string(got), "m/internal/db m/internal/pricing") || strings.Contains(string(got), "httpapi") {
			t.Errorf("%s: %v, ran %q\n%s", name, err, got, out)
		}
	}
}
