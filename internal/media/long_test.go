package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The plaza's videos (docs/PLAZA_VIDEO_DESIGN.md §8), here and behind the
// server: pieces joined, a file kept or drawn again, what is refused.

// ff makes a file with ffmpeg; the last argument is its name.
func ff(t *testing.T, args ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), args[len(args)-1])
	args[len(args)-1] = out
	if b, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, b)
	}
	return out
}

// segment is a piece as the browser makes it: from second at of a test
// picture that counts, secs long, with a tone.
func segment(t *testing.T, at, secs float64, size string, more ...string) string {
	t.Helper()
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	args := []string{"-f", "lavfi", "-i", "testsrc2=s=" + size + ":r=30:d=" + f(at+secs), "-f", "lavfi", "-i", "sine=f=440:r=48000:d=" + f(at+secs)}
	args = append(args, "-ss", f(at), "-t", f(secs), "-c:v", "libx264", "-preset", "ultrafast", "-g", "60", "-pix_fmt", "yuv420p", "-c:a", "aac", "-ac", "2", "-b:a", "96k")
	return ff(t, append(append(args, more...), "-movflags", "+faststart", "seg.mp4")...)
}

func filePieces(t *testing.T, paths ...string) io.ReadCloser {
	t.Helper()
	var ps []Piece
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		ps = append(ps, Piece{Size: st.Size(), Open: func() (io.ReadCloser, error) { return os.Open(p) }})
	}
	return Pieces(ps)
}

// slices is a file in pieces of n bytes.
func slices(t *testing.T, path string, n int) io.ReadCloser {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var ps []Piece
	for len(b) > 0 {
		k := min(n, len(b))
		one := b[:k]
		b = b[k:]
		ps = append(ps, Piece{Size: int64(k), Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(one)), nil }})
	}
	return Pieces(ps)
}

// saved writes what came back to a file and looks at it.
func saved(t *testing.T, v *LongVideo) *clip {
	t.Helper()
	defer v.Close()
	path := filepath.Join(t.TempDir(), "out.mp4")
	b, err := io.ReadAll(v.Body)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(b)) != v.Size {
		t.Fatalf("%d bytes, said to be %d", len(b), v.Size)
	}
	// the index is in front: a player starts before it has all of it
	if m, d := bytes.Index(b, []byte("moov")), bytes.Index(b, []byte("mdat")); m < 0 || m > d {
		t.Fatalf("the index is not in front (%d, %d)", m, d)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := look(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func frames(t *testing.T, path string) int {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-count_packets", "-select_streams", "v:0", "-show_entries", "stream=nb_read_packets", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimRight(strings.TrimSpace(string(out)), ",")))
	return n
}

func TestLongJoin(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	segs := []string{segment(t, 0, 4, "640x360"), segment(t, 4, 4, "640x360"), segment(t, 8, 2.5, "640x360")}
	for name, w := range map[string]Worker{"local": Local{}, "remote": remote(t)} {
		v, err := w.Long(ctx, filePieces(t, segs...), LongIn{Segs: true, Every: 10})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// 10.5 s of it, joined as it came; a short one gets a frame a second
		if v.Rendered || !v.Audio || math.Abs(v.Seconds-10.5) > 0.05 || v.Width != 640 || v.Height != 360 {
			t.Fatalf("%s: %+v", name, v.LongInfo)
		}
		if len(v.Sheets) != 1 || v.Cols != 4 || v.Rows != 3 || len(v.Times) < 5 || v.Times[0] != 0 {
			t.Fatalf("%s: %d sheets, %+v", name, len(v.Sheets), v.LongInfo)
		}
		if p, err := jpeg.DecodeConfig(bytes.NewReader(v.Sheets[0])); err != nil || p.Width != 1280 || p.Height != 540 {
			t.Fatalf("%s: a sheet of %+v, %v", name, p, err)
		}
		c := saved(t, v)
		if n := frames(t, c.path); n != 315 || c.a == nil || c.a.codec != "aac" || math.Abs(c.a.secs-10.5) > 0.06 {
			t.Fatalf("%s: %d frames, sound %+v", name, n, c.a)
		}
	}
	// a single piece, and pieces without sound
	v, err := Local{}.Long(ctx, filePieces(t, segs[0]), LongIn{Segs: true})
	if err != nil || len(v.Sheets) != 0 || math.Abs(v.Seconds-4) > 0.05 {
		t.Fatalf("one piece: %v %+v", err, v)
	}
	v.Close()
	mute := segment(t, 0, 2, "640x360", "-an")
	if v, err = (Local{}).Long(ctx, filePieces(t, mute, mute), LongIn{Segs: true}); err != nil || v.Audio || math.Abs(v.Seconds-4) > 0.05 {
		t.Fatalf("no sound: %v %+v", err, v)
	}
	v.Close()
}

// Sound that is not AAC, that stops in one piece or is not there in one, is
// made again and stays with its picture.
func TestLongSound(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	opus := func(at float64) string { return segment(t, at, 3, "320x240", "-c:a", "libopus") }
	v, err := Local{}.Long(ctx, filePieces(t, opus(0), opus(3)), LongIn{Segs: true})
	if err != nil {
		t.Fatal(err)
	}
	c := saved(t, v)
	if v.Rendered || c.a == nil || c.a.codec != "aac" || math.Abs(c.a.secs-6) > 0.06 || frames(t, c.path) != 180 {
		t.Fatalf("opus: %+v %+v", v.LongInfo, c.a)
	}
	// the first piece has a second of sound, the second none, the third all of it
	short := ff(t, "-f", "lavfi", "-i", "testsrc2=s=320x240:r=30:d=3", "-f", "lavfi", "-i", "sine=f=440:r=48000:d=1", "-c:v", "libx264", "-preset", "ultrafast",
		"-pix_fmt", "yuv420p", "-c:a", "aac", "-ac", "2", "short.mp4")
	v, err = Local{}.Long(ctx, filePieces(t, short, segment(t, 0, 3, "320x240", "-g", "250", "-an"), segment(t, 0, 3, "320x240", "-g", "250")), LongIn{Segs: true})
	if err != nil {
		t.Fatal(err)
	}
	c = saved(t, v)
	if c.a == nil || math.Abs(c.a.secs-9) > 0.06 {
		t.Fatalf("gaps: %+v", c.a)
	}
	// silent from 1 s to 6 s, heard from 6 s on
	out, err := exec.Command("ffmpeg", "-nostdin", "-i", c.path, "-af", "silencedetect=n=-50dB:d=1", "-f", "null", "-").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	at := func(key string) float64 {
		_, rest, ok := strings.Cut(string(out), key)
		if !ok {
			t.Fatalf("no %s in %s", key, out)
		}
		f, _ := strconv.ParseFloat(strings.Fields(rest)[0], 64)
		return f
	}
	if s, e := at("silence_start: "), at("silence_end: "); math.Abs(s-1) > 0.1 || math.Abs(e-6) > 0.1 {
		t.Fatalf("silent from %.2f to %.2f", s, e)
	}
}

// Pieces of two encoders are not put into one file as they are: they are drawn
// again, when that was asked for.
func TestLongPiecesDiffer(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	segs := []string{segment(t, 0, 2, "640x360"), segment(t, 2, 2, "480x270", "-profile:v", "main")}
	_, err := remote(t).Long(ctx, filePieces(t, segs...), LongIn{Segs: true})
	if e := AsError(err); e == nil || e.Code != CodeRender {
		t.Fatalf("not asked to draw it again: %v", err)
	}
	v, err := Local{}.Long(ctx, filePieces(t, segs...), LongIn{Segs: true, Render: true})
	if err != nil {
		t.Fatal(err)
	}
	c := saved(t, v)
	if !v.Rendered || c.v.w != 640 || c.v.h != 360 || math.Abs(c.v.secs-4) > 0.1 || c.a == nil || math.Abs(c.a.secs-4) > 0.1 {
		t.Fatalf("%+v %+v", v.LongInfo, c.v)
	}
}

// A file as it was: kept when it is to the standard, else drawn again.
func TestLongFile(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	good := segment(t, 0, 6, "1280x720", "-b:v", "800k", "-metadata", "location=+14.5995+120.9842/", "-metadata", "title=home")
	v, err := remote(t).Long(ctx, slices(t, good, 100_000), LongIn{Every: 10})
	if err != nil {
		t.Fatal(err)
	}
	c := saved(t, v)
	if v.Rendered || v.Width != 1280 || math.Abs(v.Seconds-6) > 0.05 {
		t.Fatalf("a good file: %+v", v.LongInfo)
	}
	// where it was filmed does not go along
	if b, _ := os.ReadFile(c.path); bytes.Contains(b, []byte("14.5995")) || bytes.Contains(b, []byte("home")) {
		t.Fatal("the place is still in the file")
	}
	// 4K at 60 on its side, from a phone
	big := ff(t, "-f", "lavfi", "-i", "testsrc2=s=3840x2160:r=60:d=3", "-f", "lavfi", "-i", "sine=f=440:r=48000:d=3", "-c:v", "libx264", "-preset", "ultrafast",
		"-pix_fmt", "yuv420p", "-c:a", "aac", "big0.mp4")
	turned := ff(t, "-display_rotation", "90", "-i", big, "-c", "copy", "big.mp4")
	_, err = Local{}.Long(ctx, slices(t, turned, SliceBytes), LongIn{})
	if e := AsError(err); e == nil || e.Code != CodeRender {
		t.Fatalf("a large file: %v", err)
	}
	v, err = remote(t).Long(ctx, slices(t, turned, SliceBytes), LongIn{Render: true, Every: 10, Start: 1, End: 2.5})
	if err != nil {
		t.Fatal(err)
	}
	c = saved(t, v)
	if !v.Rendered || c.v.w != 720 || c.v.h != 1280 || c.v.rot != 0 || c.v.fps > 30.1 || math.Abs(c.v.secs-1.5) > 0.1 || c.v.codec != "h264" {
		t.Fatalf("drawn again: %+v %+v", v.LongInfo, c.v)
	}
	if v.Cols != 6 || v.Rows != 2 || len(v.Sheets) != 1 {
		t.Fatalf("a tall video's sheet: %+v", v.LongInfo)
	}
	// a WebM of a browser, and only its frames
	webm := ff(t, "-f", "lavfi", "-i", "testsrc2=s=320x240:r=15:d=3", "-c:v", "libvpx", "-b:v", "300k", "a.webm")
	if v, err = (Local{}).Long(ctx, slices(t, webm, SliceBytes), LongIn{Render: true}); err != nil || v.Width != 320 || math.Abs(v.Seconds-3) > 0.2 {
		t.Fatalf("webm: %v %+v", err, v)
	}
	v.Close()
	v, err = remote(t).Long(ctx, slices(t, webm, SliceBytes), LongIn{SheetsOnly: true, Every: 10})
	if err != nil || v.Body != nil || len(v.Sheets) != 1 || len(v.Times) != 3 || len(v.Poster) == 0 {
		t.Fatalf("frames only: %v %+v", err, v)
	}
	v.Close()
}

// An iPhone's HDR comes out in the usual colours.
func TestLongHDR(t *testing.T) {
	needFFmpeg(t)
	hdr := ff(t, "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30:d=1", "-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-x265-params", "log-level=error:colorprim=bt2020:transfer=arib-std-b67:colormatrix=bt2020nc", "-tag:v", "hvc1",
		"-color_primaries", "bt2020", "-color_trc", "arib-std-b67", "-colorspace", "bt2020nc", "hdr.mov")
	v, err := Local{}.Long(context.Background(), slices(t, hdr, SliceBytes), LongIn{Render: true})
	if err != nil {
		t.Fatal(err)
	}
	if c := saved(t, v); c.v.codec != "h264" || c.v.pix != "yuv420p" || c.v.transfer != "bt709" {
		t.Fatalf("%+v", c.v)
	}
}

func TestLongRefused(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	seg := segment(t, 0, 3, "320x240")
	many := make([]string, SegMaxParts+1)
	for i := range many {
		many[i] = seg
	}
	text := filepath.Join(t.TempDir(), "x.mp4")
	if err := os.WriteFile(text, []byte("#EXTM3U\nfile:///etc/passwd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sound := ff(t, "-f", "lavfi", "-i", "sine=d=2", "-c:a", "aac", "s.mp4")
	for name, w := range map[string]Worker{"local": Local{}, "remote": remote(t)} {
		for what, c := range map[string]struct {
			in   []string
			opt  LongIn
			code string
		}{
			"too long":       {[]string{seg, seg}, LongIn{Segs: true, MaxSec: 3}, CodeLong},
			"too many":       {many, LongIn{Segs: true}, CodeBig},
			"no video":       {[]string{seg, text}, LongIn{Segs: true}, CodeBad},
			"only sound":     {[]string{sound}, LongIn{Segs: true}, CodeBad},
			"nothing":        {nil, LongIn{Segs: true}, CodeBad},
			"a file of text": {[]string{text}, LongIn{Render: true}, CodeBad},
		} {
			if _, err := w.Long(ctx, filePieces(t, c.in...), c.opt); AsError(err) == nil || AsError(err).Code != c.code {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
		// a piece shorter or longer than it was said to be is no video
		for _, d := range []int64{-1, 1} {
			b, _ := os.ReadFile(seg)
			ps := Pieces([]Piece{{Size: int64(len(b)) + d, Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }}})
			if _, err := w.Long(ctx, ps, LongIn{Segs: true}); err == nil || AsError(err) != nil {
				t.Errorf("%s: a piece %d off: %v", name, d, err)
			}
		}
	}
	// nothing is left on the disk, once the server is done with the last one
	var left []string
	for range 50 {
		if left, _ = filepath.Glob(filepath.Join(os.TempDir(), "long-*")); len(left) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("left behind: %v", left)
}

// A container taken over answers anything: it is not believed.
func TestLongAnswerChecked(t *testing.T) {
	frame := func(b []byte) []byte {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b)))
		return append(n[:], b...)
	}
	jpg := []byte{0xFF, 0xD8, 0xFF, 0}
	info := `{"size":16,"seconds":5,"w":1280,"h":720,"cols":4,"rows":3,"cell_w":320,"cell_h":180,"sheets":1,"times":[0]}`
	mp4 := []byte("\x00\x00\x00\x10ftypisom0000")
	read := func(parts ...[]byte) error {
		in, _ := LongIn{}.clean()
		v, err := readLong(io.NopCloser(bytes.NewReader(bytes.Join(parts, nil))), in)
		if err == nil {
			_, err = io.ReadAll(v.Body)
		}
		return err
	}
	if err := read(frame([]byte(info)), frame(jpg), frame(jpg), mp4); err != nil {
		t.Fatal(err)
	}
	for what, parts := range map[string][][]byte{
		"not JSON":       {frame([]byte("hello")), frame(jpg), frame(jpg), mp4},
		"too long":       {frame([]byte(strings.Replace(info, `"seconds":5`, `"seconds":9000`, 1))), frame(jpg), frame(jpg), mp4},
		"too large":      {frame([]byte(strings.Replace(info, `"w":1280`, `"w":3840`, 1))), frame(jpg), frame(jpg), mp4},
		"no still":       {frame([]byte(info)), frame([]byte("<svg>")), frame(jpg), mp4},
		"no MP4":         {frame([]byte(info)), frame(jpg), frame(jpg), []byte("<html>0000000000")},
		"cut off":        {frame([]byte(info)), frame(jpg), frame(jpg), mp4[:14]},
		"a large sheet":  {frame([]byte(info)), frame(jpg), {0xFF, 0xFF, 0xFF, 0xFF}},
		"sheets of what": {frame([]byte(strings.Replace(info, `"cols":4`, `"cols":400`, 1))), frame(jpg), frame(jpg), mp4},
	} {
		if err := read(parts...); err == nil || errors.Is(err, io.EOF) && what != "cut off" {
			t.Errorf("%s: %v", what, err)
		}
	}
}
