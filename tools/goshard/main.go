// Command goshard splits one Go package's tests into parts that CI runs in
// parallel jobs, each on a database of its own, and reads what `go test
// -json` wrote into a short report (.github/workflows/ci.yml).
//
//	go run ./tools/goshard run -parts 3 -part 1 ./internal/app
//	    prints the -run pattern of part 1 of 3: ^(TestA|TestB|...)$
//	go test -json ... | go run ./tools/goshard report -times times.tsv
//	    prints the failures as go test does, then the slowest tests;
//	    in GitHub Actions also the job's summary
//
// The parts are runs of whole test files in the order of their names, cut
// where the number of tests is even: tests of one file, and of files next to
// each other, stay together and in their order, as they ran when the package
// was one job (they share one database there and some read what an earlier
// one left). Every top-level test of the package is in exactly one part, but
// those of -every: checks over all a run made (internal/app's zz_*_test.go,
// docs/PRICING_CHECK.md), which every part runs at its end.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = runCmd(os.Args[2:], os.Stdout)
	case "report":
		err = reportCmd(os.Args[2:], os.Stdin, os.Stdout)
	default:
		usage()
	}
	if err == errFailed {
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "goshard:", err)
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  goshard run -parts N -part K [-shares 10,10,9] [-every GLOB] [-times FILE] [-list] DIR
  go test -json ... | goshard report [-times FILE] [-slowest 20]`)
	os.Exit(2)
}
