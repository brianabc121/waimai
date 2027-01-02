package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
)

// Local does the work in this process: in the media container, and in
// tests and on a machine without MEDIA_URL.
type Local struct{}

type ffmpegTools struct {
	once            sync.Once
	ffmpeg, ffprobe string
	// two at a time: a transcoding keeps a processor busy
	slots chan struct{}
}

var tools = &ffmpegTools{slots: make(chan struct{}, 2)}

// sheets: a few spreadsheets read at a time
var sheets = make(chan struct{}, 4)

// transcodeTimeout: a transcoding never takes this long unless something is wrong
const transcodeTimeout = 90 * time.Second

func (f *ffmpegTools) find() {
	f.once.Do(func() {
		f.ffmpeg, _ = exec.LookPath("ffmpeg")
		f.ffprobe, _ = exec.LookPath("ffprobe")
	})
}

func (Local) Recordings(context.Context) bool {
	tools.find()
	return tools.ffmpeg != "" && tools.ffprobe != ""
}

// container names the demuxer for an upload by its first bytes. ffmpeg is
// told which one to use and never guesses: formats that are lists of other
// files (playlists, concat scripts) are not among them.
func container(b []byte) string {
	switch {
	case len(b) >= 4 && bytes.Equal(b[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "matroska" // also WebM
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "mov" // MP4, M4A, QuickTime, 3GP
	case len(b) >= 4 && string(b[:4]) == "OggS":
		return "ogg"
	}
	return ""
}

// run runs one of the tools found at start (ffmpeg, ffprobe, pdfinfo,
// pdftoppm: never a name from a request) with arguments built here: paths in
// this process's own temporary directory, fixed flags and numbers. No shell.
func run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G702 -- bin is a tool found at start; args are our own paths, flags and numbers, no shell
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if len(msg) > 300 {
			msg = msg[len(msg)-300:]
		}
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(bin), err, msg)
	}
	return out.Bytes(), nil
}

// duration of a media file in seconds.
func duration(ctx context.Context, path string) (float64, error) {
	out, err := run(ctx, tools.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
}

// Transcode turns an upload into the common format (docs/RIDER_CHAT_DESIGN.md
// §5): AAC in an M4A file for a voice message, H.264 in an MP4 for a video,
// with a still picture.
func (l Local) Transcode(ctx context.Context, kind string, in []byte) (*Recording, error) {
	if kind != "voice" && kind != "voice_long" && kind != "video" {
		return nil, errKind
	}
	if !l.Recordings(ctx) {
		return nil, fail(CodeNoTools, "this server cannot take voice messages and videos")
	}
	format := container(in)
	if format == "" {
		return nil, fail(CodeBad, "the file could not be read as a recording")
	}
	select {
	case tools.slots <- struct{}{}:
		defer func() { <-tools.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, transcodeTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "media-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "in")
	if err := os.WriteFile(src, in, 0o600); err != nil {
		return nil, err
	}
	base := []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", format, "-i", src, "-map_metadata", "-1"}
	var dst string
	limit := VoiceMaxSec
	if kind == "voice_long" {
		limit = VoiceLongMaxSec
	}
	if kind == "voice" || kind == "voice_long" {
		dst = filepath.Join(dir, "out.m4a")
		_, err = run(ctx, tools.ffmpeg, append(base, "-vn", "-ac", "1", "-ar", "24000", "-c:a", "aac", "-b:a", "32k",
			"-t", strconv.Itoa(limit+2), "-movflags", "+faststart", "-f", "mp4", dst)...)
	} else {
		limit = VideoMaxSec
		dst = filepath.Join(dir, "out.mp4")
		_, err = run(ctx, tools.ffmpeg, append(base,
			"-vf", "scale='min(1280,iw)':'min(1280,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,format=yuv420p",
			"-r", "30", "-c:v", "libx264", "-preset", "veryfast", "-crf", "28", "-c:a", "aac", "-ac", "1", "-b:a", "64k",
			"-t", strconv.Itoa(limit+2), "-movflags", "+faststart", "-f", "mp4", dst)...)
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fail(CodeBad, "the file could not be read as a recording")
	}
	// a length that cannot be read is not a short recording (review
	// 5b80f72 B33-14): the time ran out, or the file is not one
	d, err := duration(ctx, dst)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, ctx.Err()
		}
		return nil, fail(CodeBad, "the file could not be read as a recording")
	}
	if d < 0.5 {
		return nil, fail(CodeShort, "the recording is too short")
	}
	if d > float64(limit)+1.5 {
		return nil, fail(CodeLong, fmt.Sprintf("the recording is longer than %d seconds", limit))
	}
	out := &Recording{Seconds: min(max(int(math.Round(d)), 1), limit)}
	if out.Content, err = os.ReadFile(dst); err != nil {
		return nil, err
	}
	if kind == "video" {
		jpg := filepath.Join(dir, "poster.jpg")
		if _, err := run(ctx, tools.ffmpeg, "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", "mov", "-i", dst,
			"-frames:v", "1", "-vf", "scale='min(480,iw)':-2", "-q:v", "6", "-f", "mjpeg", jpg); err != nil {
			return nil, fail(CodeBad, "the file could not be read as a recording")
		}
		if out.Poster, err = os.ReadFile(jpg); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Sheet reads the first sheet of a workbook, row by row as the sheet has
// them (a row left empty in the middle comes as an empty row).
func (Local) Sheet(ctx context.Context, in []byte, raw bool) ([][]string, error) {
	select {
	case sheets <- struct{}{}:
		defer func() { <-sheets }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	f, err := excelize.OpenReader(bytes.NewReader(in), excelize.Options{RawCellValue: raw, UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 32 << 20})
	if err != nil {
		return nil, fail(CodeNotSheet, "the file could not be read as a spreadsheet (.xlsx)")
	}
	defer f.Close()
	list := f.GetSheetList()
	if len(list) == 0 {
		return nil, fail(CodeNoSheets, "the workbook has no sheets")
	}
	it, err := f.Rows(list[0])
	if err != nil {
		return nil, fail(CodeSheet, "the first sheet could not be read")
	}
	defer it.Close()
	out := [][]string{}
	cells := 0
	for it.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := it.Columns()
		if err != nil {
			e := fail(CodeRow, fmt.Sprintf("row %d could not be read", len(out)+1))
			e.Row = len(out) + 1
			return nil, e
		}
		cells += len(row)
		if len(out) >= SheetMaxRows || cells > SheetMaxCells {
			return nil, fail(CodeBig, fmt.Sprintf("the sheet has more than %d rows", SheetMaxRows))
		}
		out = append(out, row)
	}
	return out, nil
}
