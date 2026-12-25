package media

import (
	"io/fs"
	"log"
	"os"
	"strings"
)

// workDirs are how the folders a job works in begin (os.MkdirTemp): a job
// removes its own when it is done.
var workDirs = []string{"long-", "media-", "training-", "pdf-", "sticker-"}

// ClearWork removes what the jobs of the process before this one left in
// their folder: stopped half-way (an upgrade, the memory limit), a job does
// not get to remove its files, and a post's video is up to 4 GB on a disk
// that outlives the container (review d70f746 B33-4). Only the media
// container calls it, as it starts, and only where TMPDIR names the folder
// that is its own: the machine's /tmp may be somebody else's.
func ClearWork() {
	dir := os.Getenv("TMPDIR")
	if dir == "" {
		return
	}
	// what is removed is inside the folder, whatever a name or a link in it says
	root, err := os.OpenRoot(dir)
	if err != nil {
		log.Printf("media: what was left in %s: %v", dir, err)
		return
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		log.Printf("media: what was left in %s: %v", dir, err)
		return
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() || !hasAnyPrefix(e.Name(), workDirs) {
			continue
		}
		if err := root.RemoveAll(e.Name()); err != nil {
			log.Printf("media: what was left in %s: %v", dir, err)
			continue
		}
		n++
	}
	if n > 0 {
		log.Printf("media: %d folders of jobs that were stopped half-way are gone from %s", n, dir)
	}
}

func hasAnyPrefix(s string, list []string) bool {
	for _, p := range list {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
