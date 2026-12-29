package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// testFile is one *_test.go file and the top-level tests in it, in order.
type testFile struct {
	name  string
	tests []string
}

// listTests reads the test files of dir in the order of their names, as go
// test does, and the tests, examples and fuzz targets in each: every name
// -run matches at the top level. A name in two files (one per build tag) is
// kept in the first.
func listTests(dir string) ([]testFile, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	fset := token.NewFileSet()
	seen := map[string]bool{}
	var out []testFile
	for _, path := range paths {
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		tf := testFile{name: filepath.Base(path)}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			name := fn.Name.Name
			if !isTestFunc(name, fn.Type) || seen[name] {
				continue
			}
			seen[name] = true
			tf.tests = append(tf.tests, name)
		}
		out = append(out, tf)
	}
	return out, nil
}

// isTestFunc says go test runs the function as a test (func TestX(*testing.T)),
// a fuzz target (func FuzzX(*testing.F)) or an example (func ExampleX()), as
// cmd/go reads them.
func isTestFunc(name string, t *ast.FuncType) bool {
	params := 0
	if t.Params != nil {
		params = len(t.Params.List)
	}
	switch {
	case hasTestPrefix(name, "Test") && name != "TestMain":
		return params == 1 && isTestingPtr(t.Params.List[0].Type, "T")
	case hasTestPrefix(name, "Fuzz"):
		return params == 1 && isTestingPtr(t.Params.List[0].Type, "F")
	case hasTestPrefix(name, "Example"):
		return params == 0
	}
	return false
}

// hasTestPrefix is cmd/go's isTest: the prefix, then nothing or a letter
// that is not lower case.
func hasTestPrefix(name, prefix string) bool {
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	if len(name) == len(prefix) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(name[len(prefix):])
	return !unicode.IsLower(r)
}

func isTestingPtr(e ast.Expr, typ string) bool {
	star, ok := e.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == typ
}

// split cuts the files into len(shares) runs in their order, each with about
// its share of the weight; a part can be empty when there are fewer files
// than parts. weight gives a test's weight.
func split(files []testFile, shares []float64, weight func(string) float64) [][]testFile {
	prefix := make([]float64, len(files)+1)
	for i, f := range files {
		w := 0.0
		for _, t := range f.tests {
			w += weight(t)
		}
		prefix[i+1] = prefix[i] + w
	}
	total, sum := prefix[len(files)], 0.0
	for _, s := range shares {
		sum += s
	}
	parts := make([][]testFile, len(shares))
	from, acc := 0, 0.0
	for k := range shares {
		to := len(files)
		if k < len(shares)-1 {
			acc += shares[k]
			target := total * acc / sum
			// the cut closest to the target, never before the last one
			to = from
			for i := from; i <= len(files); i++ {
				if abs(prefix[i]-target) <= abs(prefix[to]-target) {
					to = i
				}
				if prefix[i] > target {
					break
				}
			}
		}
		parts[k] = files[from:to]
		from = to
	}
	return parts
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// apart takes out the files whose names match glob, which every part runs.
// They must come after all the others, as go test runs them at the end.
func apart(files []testFile, glob string) (rest, every []testFile, err error) {
	if glob == "" {
		return files, nil, nil
	}
	for _, f := range files {
		ok, err := filepath.Match(glob, f.name)
		if err != nil {
			return nil, nil, fmt.Errorf("-every: %v", err)
		}
		switch {
		case ok:
			every = append(every, f)
		case len(every) > 0:
			return nil, nil, fmt.Errorf("-every: %s comes after %s: go test would run it after the checks", f.name, every[0].name)
		default:
			rest = append(rest, f)
		}
	}
	return rest, every, nil
}

// pattern is the -run pattern of exactly these tests; ^$ runs none.
func pattern(files []testFile) string {
	var names []string
	for _, f := range files {
		names = append(names, f.tests...)
	}
	if len(names) == 0 {
		return "^$"
	}
	return "^(" + strings.Join(names, "|") + ")$"
}

// readTimes reads the seconds of the tests in dir from a file report -times wrote
// (package, test, seconds, result; tab between). Subtests are left out, and
// so are the other packages the jobs ran: their quick tests made a new test
// here count as nearly nothing (review bea0966 B33-12).
func readTimes(r io.Reader, dir string) (map[string]float64, error) {
	out := map[string]float64{}
	in := "/" + strings.Trim(filepath.ToSlash(filepath.Clean(dir)), "/")
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		cols := strings.Split(sc.Text(), "\t")
		if len(cols) < 3 || !strings.HasSuffix("/"+cols[0], in) || strings.Contains(cols[1], "/") {
			continue
		}
		s, err := strconv.ParseFloat(cols[2], 64)
		if err != nil {
			continue
		}
		out[cols[1]] += s
	}
	return out, sc.Err()
}

// weigher weighs a test by its seconds in times; a test with none weighs
// the mean of those that have, so a new test counts as an average one. With
// no times every test weighs 1.
func weigher(times map[string]float64) func(string) float64 {
	if len(times) == 0 {
		return func(string) float64 { return 1 }
	}
	mean := 0.0
	for _, s := range times {
		mean += s
	}
	mean /= float64(len(times))
	return func(t string) float64 {
		if s, ok := times[t]; ok {
			return s + 0.01
		}
		return mean
	}
}

func parseShares(s string, parts int) ([]float64, error) {
	if s == "" {
		out := make([]float64, parts)
		for i := range out {
			out[i] = 1
		}
		return out, nil
	}
	var out []float64
	for _, x := range strings.Split(s, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || v < 0 {
			return nil, fmt.Errorf("-shares: %q is not a share", x)
		}
		out = append(out, v)
	}
	if len(out) != parts {
		return nil, fmt.Errorf("-shares: %d shares for %d parts", len(out), parts)
	}
	return out, nil
}

func runCmd(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	parts := fs.Int("parts", 0, "how many parts")
	part := fs.Int("part", 0, "which part, from 1")
	shares := fs.String("shares", "", "each part's share of the tests, e.g. 10,10,9 (default even)")
	timesFile := fs.String("times", "", "seconds of each test, as report -times wrote (default: count the tests)")
	every := fs.String("every", "", "test files every part runs at its end, as a glob of their names (e.g. 'zz_*_test.go': checks over what the part's tests made)")
	list := fs.Bool("list", false, "print each part's files and tests instead of the pattern")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("run: one directory")
	}
	if *parts < 1 || *part < 1 || *part > *parts {
		return fmt.Errorf("run: part %d of %d", *part, *parts)
	}
	sh, err := parseShares(*shares, *parts)
	if err != nil {
		return err
	}
	var times map[string]float64
	if *timesFile != "" {
		fh, err := os.Open(*timesFile)
		if err != nil {
			return err
		}
		times, err = readTimes(fh, fs.Arg(0))
		fh.Close()
		if err != nil {
			return err
		}
	}
	files, err := listTests(fs.Arg(0))
	if err != nil {
		return err
	}
	files, last, err := apart(files, *every)
	if err != nil {
		return err
	}
	cut := split(files, sh, weigher(times))
	for k := range cut {
		cut[k] = append(cut[k][:len(cut[k]):len(cut[k])], last...)
	}
	if *list {
		for k, p := range cut {
			n := 0
			for _, f := range p {
				n += len(f.tests)
			}
			if len(p) == 0 {
				fmt.Fprintf(w, "part %d: no files\n", k+1)
				continue
			}
			fmt.Fprintf(w, "part %d: %d files, %d tests, %s … %s\n", k+1, len(p), n, p[0].name, p[len(p)-1].name)
		}
		return nil
	}
	fmt.Fprintln(w, pattern(cut[*part-1]))
	return nil
}
