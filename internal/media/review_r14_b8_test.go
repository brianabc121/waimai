package media

import (
	"os"
	"testing"
	"time"
)

// B28b-1: a process whose folder another one cleared away (it stood still for
// more than ten minutes) makes it again, and its jobs go on.
func TestR14WorkFolderMadeAgain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	defer OwnWork(t.Context())()
	own := os.Getenv("TMPDIR")
	clearWork(dir, time.Now().Add(2*workGone)) // the other process, as time stood still here
	if _, err := os.MkdirTemp("", "long-"); err == nil {
		t.Fatal("the folder is there still")
	}
	keepWork(own, time.Now())
	if _, err := os.MkdirTemp("", "long-"); err != nil {
		t.Fatalf("a job after that: %v", err)
	}
	keepWork(own, time.Now())
	if i, err := os.Stat(own); err != nil || time.Since(i.ModTime()) > time.Minute {
		t.Fatalf("at work: %v %v", i, err)
	}
}
