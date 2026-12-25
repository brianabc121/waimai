package media

import (
	"os"
	"path/filepath"
	"regexp"
	stdslices "slices"
	"strings"
	"testing"
)

// B33-4: what a job that was stopped half-way left on the disk is gone once
// the media container starts again; nothing else in the folder is touched.
func TestReviewR12B8WorkOfBeforeIsCleared(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"long-1/pieces", "training-2", "media-3", "pdf-4", "sticker-5", "keep/long-6"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"long-1/pieces/0", "long-list.txt", "keep/x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", dir)
	ClearWork()
	var left []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if want := []string{"keep", "long-list.txt"}; !stdslices.Equal(left, want) {
		t.Fatalf("left in the folder: %v, want %v", left, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "keep", "long-6")); err != nil {
		t.Fatalf("a folder inside another: %v", err)
	}
	// the machine's own /tmp is not the container's to clear
	t.Setenv("TMPDIR", "")
	ClearWork()
}

// Every folder a job makes for itself is one that is cleared.
func TestReviewR12B8WorkDirsAreAllNamed(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	re := regexp.MustCompile(`os\.MkdirTemp\("", "([^"]*)"\)`)
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			if n++; !stdslices.Contains(workDirs, m[1]) {
				t.Errorf("%s makes %s…, which is not cleared (workDirs)", f, m[1])
			}
		}
	}
	if n == 0 {
		t.Fatal("no folder found: how they are made changed")
	}
}
