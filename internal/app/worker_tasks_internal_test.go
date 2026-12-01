package app

import (
	"os"
	"regexp"
	"testing"
)

// review 58fcf7d L33: every task the worker runs is in workerTasks, so the
// platform's monitor shows it, and the monitor has a name for each.
func TestReviewWorkerTasksListed(t *testing.T) {
	src, err := os.ReadFile("worker.go")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, d := range workerTasks {
		listed[d.Name] = true
	}
	run := regexp.MustCompile(`runTask\(ctx, "([a-z_]+)"`).FindAllSubmatch(src, -1)
	if len(run) < 10 {
		t.Fatalf("found only %d tasks run", len(run))
	}
	for _, m := range run {
		if !listed[string(m[1])] {
			t.Errorf("the worker runs %s, which the monitor does not list", m[1])
		}
	}
	strings, err := os.ReadFile("../../web/src/views/admin/strings.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name := range listed {
		if !regexp.MustCompile(`'ad\.task\.` + name + `'`).Match(strings) {
			t.Errorf("the monitor has no name for %s", name)
		}
	}
}
