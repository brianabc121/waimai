package media

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// workName is how the folder of one media process begins, in the folder
	// TMPDIR names.
	workName = "waimai-media-"
	// workTouch: a process at work says so on its folder this often; one not
	// touched for workGone is of a process that is gone.
	workTouch = time.Minute
	workGone  = 10 * time.Minute
)

// OwnWork gives this process a folder of its own inside the one TMPDIR
// names, where its jobs then work (os.MkdirTemp), and removes those of
// processes that are gone: stopped half-way (an upgrade, the memory limit),
// a job does not get to remove its files, and a post's video is up to 4 GB
// on a disk that outlives the container (review d70f746 B33-4). It took
// everything in TMPDIR that a job may have made for left behind before: a
// second media container beside it, or the API on a Mac, lost the files it
// was working on (review bea0966 B25…B32-4). Without TMPDIR nothing is
// done: the machine's /tmp is cleared by the machine. done removes the
// folder, as the process ends.
func OwnWork(ctx context.Context) (done func()) {
	dir := os.Getenv("TMPDIR")
	if dir == "" {
		return func() {}
	}
	own, err := os.MkdirTemp(dir, workName)
	if err != nil {
		log.Printf("media: a folder of its own in %s: %v", dir, err)
		return func() {}
	}
	if err := os.Setenv("TMPDIR", own); err != nil {
		log.Printf("media: TMPDIR: %v", err)
	}
	clearWork(dir, time.Now())
	go func() {
		t := time.NewTicker(workTouch)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				keepWork(own, now)
				clearWork(dir, now)
			}
		}
	}()
	return func() {
		root, err := os.OpenRoot(dir) // inside the folder only, as clearWork
		if err == nil {
			err = root.RemoveAll(filepath.Base(own))
			root.Close()
		}
		if err != nil {
			log.Printf("media: %s: %v", own, err)
		}
	}
}

// keepWork says on this process's folder that it is at work. One that is not
// there is made again: another process took it for gone while this one stood
// still (the machine asleep), and every job after that failed until somebody
// started it again (review 1184f67 B28b-1).
func keepWork(own string, now time.Time) {
	root, err := os.OpenRoot(filepath.Dir(own)) // inside the folder only, as clearWork
	if err != nil {
		log.Printf("media: %s: %v", own, err)
		return
	}
	defer root.Close()
	name := filepath.Base(own)
	err = root.Chtimes(name, now, now)
	if errors.Is(err, fs.ErrNotExist) {
		if err = root.Mkdir(name, 0o700); err == nil {
			log.Printf("media: %s was cleared away and is made again", own)
		}
	}
	if err != nil {
		log.Printf("media: %s: %v", own, err)
	}
}

// clearWork removes the folders of media processes that are gone.
func clearWork(dir string, now time.Time) {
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
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), workName) {
			continue
		}
		i, err := e.Info()
		if err != nil || now.Sub(i.ModTime()) < workGone {
			continue // gone meanwhile, or at work
		}
		if err := root.RemoveAll(e.Name()); err != nil {
			log.Printf("media: what was left in %s: %v", dir, err)
			continue
		}
		log.Printf("media: %s, of jobs that were stopped half-way, is gone", filepath.Join(dir, e.Name()))
	}
}
