// Command reviewscope keeps the code review ledger in docs/reviews/
// (docs/CODE_REVIEW_DESIGN.md): which code each review looked at, and from
// that, which code nobody has reviewed yet.
//
// A line of a file counts as reviewed when a review saw the whole file at a
// commit that already had the line (git blame says which pull request wrote
// it), or when a review saw that pull request's change to that file. Pull
// requests that fix review findings are changes like any other.
//
//	go run ./tools/reviewscope status                     what is left, by chunk and by pull request
//	go run ./tools/reviewscope plan -mode new -id R11 -out DIR
//	go run ./tools/reviewscope record -plan DIR -done all   write docs/reviews/coverage/R11.json
//	go run ./tools/reviewscope prs                        each pull request since the last full review
//
// It only reads git and docs/reviews/; it never touches a database.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "status":
		err = cmdStatus(os.Args[2:])
	case "plan":
		err = cmdPlan(os.Args[2:])
	case "record":
		err = cmdRecord(os.Args[2:])
	case "prs":
		err = cmdPRs(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "reviewscope:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, strings.TrimSpace(`
reviewscope status [-rev main]
reviewscope plan   -mode new|full|pick [-id R11] [-out DIR] [-chunks B01,F02] [-prs 483-493] [-rev main]
reviewscope record -plan DIR -done all|B01,B02 [-incomplete B05] [-finish]
reviewscope prs    [-since R7] [-rev main]

The ledger is docs/reviews/ (docs/CODE_REVIEW_DESIGN.md).`))
}

// common flags of every command
type common struct {
	root string
	rev  string
}

func addCommon(fs *flag.FlagSet) *common {
	c := &common{}
	fs.StringVar(&c.root, "root", "", "repository root (default: the git top level of the working directory)")
	fs.StringVar(&c.rev, "rev", "HEAD", "the commit to look at, usually main")
	return c
}

func (c *common) open() (*Repo, *Config, *Ledger, error) {
	root := c.root
	if root == "" {
		out, err := runGit(".", "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, nil, nil, err
		}
		root = strings.TrimSpace(out)
	}
	repo, err := OpenRepo(root, c.rev)
	if err != nil {
		return nil, nil, nil, err
	}
	cfg, err := LoadConfig(root)
	if err != nil {
		return nil, nil, nil, err
	}
	led, err := LoadLedger(root)
	if err != nil {
		return nil, nil, nil, err
	}
	return repo, cfg, led, nil
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	c := addCommon(fs)
	top := fs.Int("top", 20, "how many pull requests to list")
	_ = fs.Parse(args)
	repo, cfg, led, err := c.open()
	if err != nil {
		return err
	}
	scan, err := Scan(repo, cfg, led)
	if err != nil {
		return err
	}
	return WriteStatus(os.Stdout, repo, cfg, led, scan, *top)
}

func cmdPlan(args []string) error {
	fs := flag.NewFlagSet("plan", flag.ExitOnError)
	c := addCommon(fs)
	mode := fs.String("mode", "new", "new (only what nobody reviewed), full (the whole repository) or pick (-chunks and/or -prs)")
	id := fs.String("id", "", "the review's number, like R11 (default: the next one in the ledger)")
	out := fs.String("out", "", "directory for plan.json and each chunk's files (default: <temp>/review/<id>)")
	chunks := fs.String("chunks", "", "pick: chunk codes to review whole, comma separated")
	prs := fs.String("prs", "", "pick: pull requests to review, like 483-493,497")
	_ = fs.Parse(args)
	repo, cfg, led, err := c.open()
	if err != nil {
		return err
	}
	if *id == "" {
		*id = led.NextID()
	}
	if *out == "" {
		*out = filepath.Join(os.TempDir(), "review", *id)
	}
	fmt.Printf("计划写在 %s\n", *out)
	p, err := MakePlan(repo, cfg, led, PlanOptions{Mode: *mode, ID: *id, Chunks: splitList(*chunks), PRs: *prs})
	if err != nil {
		return err
	}
	if err := WritePlan(repo, p, *out); err != nil {
		return err
	}
	return WritePlanSummary(os.Stdout, cfg, p)
}

func cmdRecord(args []string) error {
	fs := flag.NewFlagSet("record", flag.ExitOnError)
	c := addCommon(fs)
	dir := fs.String("plan", "", "the plan directory")
	done := fs.String("done", "", "chunks that finished: all, or codes like B01,B02")
	incomplete := fs.String("incomplete", "", "chunks that ran but did not list every finding (they will be reviewed again)")
	date := fs.String("date", "", "the review's date (default: the plan's)")
	finish := fs.Bool("finish", false, "every chunk has run: mark the review done")
	_ = fs.Parse(args)
	// -finish alone marks done a review whose chunks were all written down
	// in earlier steps, -incomplete alone writes down a chunk that did not
	// list every finding: neither needs a chunk made up for -done (review
	// 21f1e0c B33-12)
	if *dir == "" || *done == "" && *incomplete == "" && !*finish {
		return fmt.Errorf("record needs -plan and at least one of -done, -incomplete, -finish")
	}
	repo, _, _, err := c.open()
	if err != nil {
		return err
	}
	p, err := ReadPlan(*dir)
	if err != nil {
		return err
	}
	path, r, err := Record(repo.Root, p, RecordOptions{Done: splitList(*done), Incomplete: splitList(*incomplete), Date: *date, Finish: *finish})
	if err != nil {
		return err
	}
	fmt.Printf("%s：登记了 %d 块，写在 %s（状态：%s）\n", r.ID, len(r.Chunks), path, r.Status)
	return nil
}

func cmdPRs(args []string) error {
	fs := flag.NewFlagSet("prs", flag.ExitOnError)
	c := addCommon(fs)
	since := fs.String("since", "", "a review id; list the pull requests after its base (default: the last full review)")
	_ = fs.Parse(args)
	repo, cfg, led, err := c.open()
	if err != nil {
		return err
	}
	scan, err := Scan(repo, cfg, led)
	if err != nil {
		return err
	}
	return WritePRs(os.Stdout, repo, led, scan, *since)
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}
