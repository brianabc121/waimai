package media

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The videos and documents of training manuals (docs/TRAINING_DESIGN.md §12):
// a video a store filmed on a phone becomes an H.264 MP4 of at most 720p, a
// PDF becomes one picture per page. Both are large, so they come in and go
// out as streams and wait in temporary files, never whole in memory.

// Limits of the training files.
const (
	// TrainingVideoMaxBytes and TrainingVideoMaxSec: what a store may upload
	TrainingVideoMaxBytes = 500 << 20
	TrainingVideoMaxSec   = 20 * 60
	// TrainingPDFMaxBytes and TrainingPDFMaxPages: a PDF, and the pages of it
	// that become pictures
	TrainingPDFMaxBytes = 50 << 20
	TrainingPDFMaxPages = 200
	// a page is drawn this many pixels on its long side
	pageSide = 2000
	// what comes back is never larger than this
	videoOutMax = 1 << 30
	pageOutMax  = 8 << 20
)

// Video is a transcoded training video. File is the MP4 in a temporary file;
// Done removes it.
type Video struct {
	File    *os.File
	dir     string
	Size    int64
	Seconds int
	Width   int
	Height  int
	Poster  []byte // a JPEG still
}

// Done closes and removes the video's file.
func (v *Video) Done() {
	if v == nil {
		return
	}
	if v.File != nil {
		v.File.Close()
	}
	if v.dir != "" {
		os.RemoveAll(v.dir)
	}
}

// Pages are the pages of a PDF as JPEG pictures in a temporary directory, the
// first ones up to the limit asked for; Count is how many the PDF has.
type Pages struct {
	Dir   string
	Files []string
	Count int
}

// Done removes the pictures.
func (p *Pages) Done() {
	if p != nil && p.Dir != "" {
		os.RemoveAll(p.Dir)
	}
}

// one video at a time: a 20-minute video keeps a processor busy for minutes
// (docs/TRAINING_DESIGN.md §12.4), and two PDFs at a time
var (
	videoSlot = make(chan struct{}, 1)
	pdfSlots  = make(chan struct{}, 2)
)

const (
	videoTimeout = 40 * time.Minute
	pdfTimeout   = 10 * time.Minute
	// videoWait: how long a video waits for the one before it; the caller
	// waits for the wait and the work (remote.go, server.go)
	videoWait = 10 * time.Minute
)

type popplerTools struct {
	once              sync.Once
	pdftoppm, pdfinfo string
}

var poppler = &popplerTools{}

func (p *popplerTools) find() {
	p.once.Do(func() {
		p.pdftoppm, _ = exec.LookPath("pdftoppm")
		p.pdfinfo, _ = exec.LookPath("pdfinfo")
	})
}

// Documents says whether PDFs can be turned into pictures here.
func (Local) Documents(context.Context) bool {
	poppler.find()
	return poppler.pdftoppm != "" && poppler.pdfinfo != ""
}

func slot(ctx context.Context, ch chan struct{}) (func(), error) {
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// errBusy: the work waited too long for its turn. It is no answer about the
// file (not an *Error): the caller tries again later.
var errBusy = errors.New("media: busy with other videos, try again later")

// slotWithin takes a turn of ch, waiting at most wait.
func slotWithin(ctx context.Context, ch chan struct{}, wait time.Duration) (func(), error) {
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-t.C:
		return nil, errBusy
	}
}

// spool writes at most max bytes of in to a file in dir: the file is too
// large when there are more.
func spool(dir string, in io.Reader, max int64) (string, []byte, error) {
	path := filepath.Join(dir, "in")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", nil, err
	}
	n, err := io.Copy(f, io.LimitReader(in, max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", nil, err
	}
	if n > max {
		return "", nil, fail(CodeBig, "the file is too large")
	}
	head := make([]byte, 64)
	f, err = os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()
	k, _ := io.ReadFull(f, head)
	return path, head[:k], nil
}

// probeVideo answers the length and the picture size of a video file.
func probeVideo(ctx context.Context, path, format string) (float64, int, int, error) {
	args := []string{"-v", "error", "-protocol_whitelist", "file"}
	if format != "" {
		args = append(args, "-f", format)
	}
	args = append(args, "-select_streams", "v:0", "-show_entries", "stream=width,height:format=duration", "-of", "default=nw=1", path)
	out, err := run(ctx, tools.ffprobe, args...)
	if err != nil {
		return 0, 0, 0, err
	}
	var d float64
	var w, h int
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "duration":
			d, _ = strconv.ParseFloat(v, 64)
		case "width":
			w, _ = strconv.Atoi(v)
		case "height":
			h, _ = strconv.Atoi(v)
		}
	}
	return d, w, h, nil
}

// Video turns a training video of at most maxSec seconds into an H.264 MP4
// whose long side is at most 1280 and short side at most 720, with a still.
func (l Local) Video(ctx context.Context, in io.Reader, maxSec int) (*Video, error) {
	if maxSec <= 0 || maxSec > TrainingVideoMaxSec {
		maxSec = TrainingVideoMaxSec
	}
	if !l.Recordings(ctx) {
		return nil, fail(CodeNoTools, "this server cannot take videos")
	}
	dir, err := os.MkdirTemp("", "training-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	src, head, err := spool(dir, in, TrainingVideoMaxBytes)
	if err != nil {
		return nil, err
	}
	format := container(head)
	if format == "" {
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	// One video at a time. One that waits longer than videoWait is answered
	// "busy" and tried again later (the job's next try), so that the wait and
	// the work stay within what the caller waits (review 5b80f72 B33-7).
	done, err := slotWithin(ctx, videoSlot, videoWait)
	if err != nil {
		return nil, err
	}
	defer done()
	ctx, cancel := context.WithTimeout(ctx, videoTimeout)
	defer cancel()
	d, w, _, err := probeVideo(ctx, src, format)
	if err != nil || w == 0 {
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	if d > float64(maxSec)+2 {
		return nil, fail(CodeLong, fmt.Sprintf("the video is longer than %d minutes", maxSec/60))
	}
	dst := filepath.Join(dir, "out.mp4")
	// landscape fits in 1280×720, portrait in 720×1280; never made larger
	scale := "scale=w='if(gte(iw,ih),min(1280,iw),min(720,iw))':h='if(gte(iw,ih),min(720,ih),min(1280,ih))'" +
		":force_original_aspect_ratio=decrease:force_divisible_by=2,format=yuv420p"
	if _, err := run(ctx, tools.ffmpeg, "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", format, "-i", src,
		"-map_metadata", "-1", "-map", "0:v:0", "-map", "0:a:0?", "-vf", scale, "-r", "30", "-c:v", "libx264", "-preset", "veryfast",
		"-crf", "26", "-maxrate", "2500k", "-bufsize", "5000k", "-c:a", "aac", "-ac", "2", "-b:a", "96k",
		"-t", strconv.Itoa(maxSec+3), "-movflags", "+faststart", "-f", "mp4", dst); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	os.Remove(src)
	d, w, h, err := probeVideo(ctx, dst, "mov")
	if err != nil || d < 0.5 {
		return nil, fail(CodeShort, "the video is too short")
	}
	// A file that does not say how long it is (a WebM a browser recorded)
	// passed the look at its length: what came out says it, and one cut at
	// the limit is refused, not kept as a whole (review 5b80f72 B33-6).
	if d > float64(maxSec)+2 {
		return nil, fail(CodeLong, fmt.Sprintf("the video is longer than %d minutes", maxSec/60))
	}
	jpg := filepath.Join(dir, "poster.jpg")
	at := "0"
	if d >= 2 {
		at = "1"
	}
	if _, err := run(ctx, tools.ffmpeg, "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-ss", at, "-f", "mov", "-i", dst,
		"-frames:v", "1", "-vf", "scale='min(640,iw)':-2", "-q:v", "5", "-f", "mjpeg", jpg); err != nil {
		return nil, fail(CodeBad, "the file could not be read as a video")
	}
	v := &Video{Seconds: max(int(math.Round(d)), 1), Width: w, Height: h, dir: dir}
	if v.Poster, err = os.ReadFile(jpg); err != nil {
		return nil, err
	}
	if v.File, err = os.Open(dst); err != nil {
		return nil, err
	}
	st, err := v.File.Stat()
	if err != nil {
		v.File.Close()
		return nil, err
	}
	v.Size = st.Size()
	// the directory goes with the video: Done removes it
	keep = true
	return v, nil
}

// PDF draws the pages of a PDF, the first maxPages of them, as JPEG pictures.
func (l Local) PDF(ctx context.Context, in io.Reader, maxPages int) (*Pages, error) {
	if maxPages <= 0 || maxPages > TrainingPDFMaxPages {
		maxPages = TrainingPDFMaxPages
	}
	if !l.Documents(ctx) {
		return nil, fail(CodeNoTools, "this server cannot take PDF files")
	}
	dir, err := os.MkdirTemp("", "pdf-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	src, head, err := spool(dir, in, TrainingPDFMaxBytes)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(head, []byte("%PDF-")) {
		return nil, fail(CodeBad, "the file is not a PDF")
	}
	done, err := slot(ctx, pdfSlots)
	if err != nil {
		return nil, err
	}
	defer done()
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	info, err := run(ctx, poppler.pdfinfo, src)
	if err != nil {
		return nil, fail(CodeBad, "the PDF could not be read (is it protected by a password?)")
	}
	count := 0
	for _, line := range strings.Split(string(info), "\n") {
		if v, ok := strings.CutPrefix(line, "Pages:"); ok {
			count, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	if count < 1 {
		return nil, fail(CodeBad, "the PDF has no pages")
	}
	last := min(count, maxPages)
	out := filepath.Join(dir, "p")
	if _, err := run(ctx, poppler.pdftoppm, "-jpeg", "-jpegopt", "quality=82", "-scale-to", strconv.Itoa(pageSide),
		"-f", "1", "-l", strconv.Itoa(last), src, out); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fail(CodeBad, "the PDF could not be read")
	}
	os.Remove(src)
	files, err := filepath.Glob(out + "-*.jpg")
	if err != nil {
		return nil, err
	}
	// p-1.jpg … p-10.jpg, or p-01.jpg …: by the number
	num := func(f string) int {
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "p-"), ".jpg"))
		return n
	}
	sort.Slice(files, func(i, j int) bool { return num(files[i]) < num(files[j]) })
	if len(files) == 0 {
		return nil, fail(CodeBad, "the PDF could not be read")
	}
	keep = true
	return &Pages{Dir: dir, Files: files, Count: count}, nil
}

// ---- over the inside network ----

// writeFrames sends files one after the other, each after its length.
func writeFrames(w io.Writer, files []string) error {
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b)))
		if _, err := w.Write(n[:]); err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return nil
}

// readFrames reads what writeFrames sent into files in dir, at most max of
// them, each a JPEG of at most pageOutMax bytes.
func readFrames(r io.Reader, dir string, max int) ([]string, error) {
	br := bufio.NewReader(r)
	var out []string
	for {
		var n [4]byte
		if _, err := io.ReadFull(br, n[:]); err == io.EOF {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		size := binary.BigEndian.Uint32(n[:])
		if size < 3 || size > pageOutMax || len(out) >= max {
			return nil, fmt.Errorf("media: the pages that came back are not pages")
		}
		b := make([]byte, size)
		if _, err := io.ReadFull(br, b); err != nil {
			return nil, err
		}
		if b[0] != 0xFF || b[1] != 0xD8 {
			return nil, fmt.Errorf("media: a page that came back is not a JPEG")
		}
		f := filepath.Join(dir, fmt.Sprintf("p-%d.jpg", len(out)+1))
		if err := os.WriteFile(f, b, 0o600); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
}
