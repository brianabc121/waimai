package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Voice messages and short videos of the rider chat
// (docs/RIDER_CHAT_DESIGN.md §5). Phones record in different formats (WebM
// with Opus on Android, MP4 on an iPhone), and not every phone plays every
// one of them, so each upload is turned into what all of them play: AAC in an
// M4A file for a voice message, H.264 in an MP4 for a video. ffmpeg does it;
// a server without ffmpeg does not offer voice messages and videos.

const (
	RiderVoiceMaxBytes = 2 << 20
	RiderVideoMaxBytes = 25 << 20
	riderVoiceMaxSec   = 60
	riderVideoMaxSec   = 30
	riderVoicesPerHour = 30
	riderVideosPerHour = 5
	// a transcoding never takes this long unless something is wrong
	riderTranscodeTimeout = 90 * time.Second
)

var errNoMediaTools = Err(http.StatusServiceUnavailable, "RIDER_CHAT_NO_MEDIA", "this server cannot take voice messages and videos")

type ffmpegTools struct {
	once            sync.Once
	ffmpeg, ffprobe string
	// two at a time: a transcoding keeps a processor busy
	slots chan struct{}
}

var mediaTools = &ffmpegTools{slots: make(chan struct{}, 2)}

func (f *ffmpegTools) find() {
	f.once.Do(func() {
		f.ffmpeg, _ = exec.LookPath("ffmpeg")
		f.ffprobe, _ = exec.LookPath("ffprobe")
	})
}

func (f *ffmpegTools) ok() bool {
	f.find()
	return f.ffmpeg != "" && f.ffprobe != ""
}

// container names the demuxer for an upload by its first bytes. ffmpeg is
// told which one to use and never guesses: formats that are lists of other
// files (playlists, concat scripts) are not among them.
func mediaContainer(b []byte) string {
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

func (f *ffmpegTools) run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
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
func (f *ffmpegTools) duration(ctx context.Context, path string) (float64, error) {
	out, err := f.run(ctx, f.ffprobe, "-v", "error", "-protocol_whitelist", "file", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
}

var errBadMedia = ErrValidation("the file could not be read as a recording")

// transcode turns an upload into the common format. kind is voice or video;
// it returns the file, a still picture (videos only) and the length in seconds.
func (f *ffmpegTools) transcode(ctx context.Context, kind string, in []byte) (content, poster []byte, sec int, err error) {
	if !f.ok() {
		return nil, nil, 0, errNoMediaTools
	}
	format := mediaContainer(in)
	if format == "" {
		return nil, nil, 0, errBadMedia
	}
	select {
	case f.slots <- struct{}{}:
		defer func() { <-f.slots }()
	case <-ctx.Done():
		return nil, nil, 0, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, riderTranscodeTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "rider-media-")
	if err != nil {
		return nil, nil, 0, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "in")
	if err := os.WriteFile(src, in, 0o600); err != nil {
		return nil, nil, 0, err
	}
	base := []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", format, "-i", src, "-map_metadata", "-1"}
	var dst string
	limit := riderVoiceMaxSec
	if kind == "voice" {
		dst = filepath.Join(dir, "out.m4a")
		_, err = f.run(ctx, f.ffmpeg, append(base, "-vn", "-ac", "1", "-ar", "24000", "-c:a", "aac", "-b:a", "32k",
			"-t", strconv.Itoa(limit+2), "-movflags", "+faststart", "-f", "mp4", dst)...)
	} else {
		limit = riderVideoMaxSec
		dst = filepath.Join(dir, "out.mp4")
		_, err = f.run(ctx, f.ffmpeg, append(base,
			"-vf", "scale='min(1280,iw)':'min(1280,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,format=yuv420p",
			"-r", "30", "-c:v", "libx264", "-preset", "veryfast", "-crf", "28", "-c:a", "aac", "-ac", "1", "-b:a", "64k",
			"-t", strconv.Itoa(limit+2), "-movflags", "+faststart", "-f", "mp4", dst)...)
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, nil, 0, err
		}
		return nil, nil, 0, errBadMedia
	}
	d, err := f.duration(ctx, dst)
	if err != nil || d < 0.5 {
		return nil, nil, 0, ErrValidation("the recording is too short")
	}
	if d > float64(limit)+1.5 {
		return nil, nil, 0, ErrValidation(fmt.Sprintf("the recording is longer than %d seconds", limit))
	}
	sec = min(max(int(math.Round(d)), 1), limit)
	if content, err = os.ReadFile(dst); err != nil {
		return nil, nil, 0, err
	}
	if kind == "video" {
		jpg := filepath.Join(dir, "poster.jpg")
		if _, err := f.run(ctx, f.ffmpeg, "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file", "-f", "mov", "-i", dst,
			"-frames:v", "1", "-vf", "scale='min(480,iw)':-2", "-q:v", "6", "-f", "mjpeg", jpg); err != nil {
			return nil, nil, 0, errBadMedia
		}
		if poster, err = os.ReadFile(jpg); err != nil {
			return nil, nil, 0, err
		}
	}
	return content, poster, sec, nil
}

// AddRiderChatVoice keeps a voice message one side recorded and returns its token.
func (a *App) AddRiderChatVoice(ctx context.Context, v RiderChatViewer, orderID int64, recording []byte) (string, error) {
	return a.addRiderRecording(ctx, v, orderID, "voice", "audio/mp4", recording, RiderVoiceMaxBytes, riderVoicesPerHour)
}

// AddRiderChatVideo keeps a short video one side took and returns its token.
func (a *App) AddRiderChatVideo(ctx context.Context, v RiderChatViewer, orderID int64, recording []byte) (string, error) {
	return a.addRiderRecording(ctx, v, orderID, "video", "video/mp4", recording, RiderVideoMaxBytes, riderVideosPerHour)
}

func (a *App) addRiderRecording(ctx context.Context, v RiderChatViewer, orderID int64, kind, mime string, recording []byte, maxBytes, perHour int) (string, error) {
	if len(recording) == 0 || len(recording) > maxBytes {
		return "", Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	}
	// refused before the work, when it is clear already that it cannot be sent
	if err := a.riderChatCanAdd(ctx, v, orderID, kind, perHour); err != nil {
		return "", err
	}
	content, poster, sec, err := mediaTools.transcode(ctx, kind, recording)
	if err != nil {
		return "", err
	}
	return a.addRiderMedia(ctx, v, orderID, kind, mime, content, poster, sec, perHour)
}
