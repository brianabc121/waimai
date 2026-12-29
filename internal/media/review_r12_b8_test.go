package media

import (
	"os"
	"path/filepath"
	"regexp"
	stdslices "slices"
	"strings"
	"testing"
	"time"
)

// B33-4: what a job that was stopped half-way left on the disk is gone once
// a media process is at work again. Review bea0966 B25…B32-4: only what a
// media process made, and none that is still at work.
func TestReviewR12B8WorkOfBeforeIsCleared(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"waimai-media-1/long-1/pieces", "waimai-media-2/media-3", "training-2", "long-1", "keep/waimai-media-3"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"waimai-media-1/long-1/pieces/0", "waimai-media-list.txt", "keep/x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// the first stopped 11 minutes ago, the second is at work beside this one
	old := time.Now().Add(-11 * time.Minute)
	for _, name := range []string{"waimai-media-1", "waimai-media-list.txt", "long-1"} {
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", dir)
	done := OwnWork(t.Context())
	own := os.Getenv("TMPDIR")
	if filepath.Dir(own) != dir || !strings.HasPrefix(filepath.Base(own), workName) {
		t.Fatalf("it works in %s", own)
	}
	left := func() (out []string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != filepath.Base(own) {
				out = append(out, e.Name())
			}
		}
		return out
	}
	want := []string{"keep", "long-1", "training-2", "waimai-media-2", "waimai-media-list.txt"}
	if got := left(); !stdslices.Equal(got, want) {
		t.Fatalf("left in the folder: %v, want %v", got, want)
	}
	// its jobs work inside its own, which goes with it
	job, err := os.MkdirTemp("", "long-")
	if err != nil || filepath.Dir(job) != own {
		t.Fatalf("a job works in %s: %v", job, err)
	}
	done()
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Fatalf("its folder: %v", err)
	}
	// the machine's own /tmp is not the container's
	t.Setenv("TMPDIR", "")
	OwnWork(t.Context())()
	if os.Getenv("TMPDIR") != "" {
		t.Fatal("a folder in the machine's /tmp")
	}
}

// Every folder a job makes for itself is in the process's own (OwnWork).
func TestReviewR12B8WorkDirsAreAllItsOwn(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	re := regexp.MustCompile(`os\.MkdirTemp\(([^,]*),`)
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "work.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if n++; m[1] != `""` {
				t.Errorf("%s makes a folder in %s, not in the process's own", f, m[1])
			}
		}
	}
	if n == 0 {
		t.Fatal("no folder found: how they are made changed")
	}
}
