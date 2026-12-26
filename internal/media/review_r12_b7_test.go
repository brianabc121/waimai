package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

// Review d70f746, batch 7: the videos put together here.

// B49-3: a browser's recording does not say how long it is. Cut at a time,
// it ends there; it went out whole, with what its sender had cut off.
func TestReviewR12B7CutWithNoLength(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	// written to a pipe, a WebM does not get its length
	b, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=15:d=8", "-c:v", "libvpx", "-b:v", "300k", "-f", "webm", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	webm := t.TempDir() + "/a.webm"
	if err := os.WriteFile(webm, b, 0o600); err != nil {
		t.Fatal(err)
	}
	(Local{}).Recordings(ctx) // the tools are looked for
	if c, err := look(ctx, webm); err != nil || c.v.secs != 0 {
		t.Fatalf("the file says how long it is: %v %+v", err, c)
	}
	v, err := remote(t).Long(ctx, slices(t, webm, SliceBytes), LongIn{Render: true, Start: 1, End: 3})
	if err != nil {
		t.Fatal(err)
	}
	if c := saved(t, v); math.Abs(c.v.secs-2) > 0.2 {
		t.Fatalf("%.2f s of 2", c.v.secs)
	}
	// two minutes kept of one longer than allowed: only what is kept counts
	if v, err = (Local{}).Long(ctx, slices(t, webm, SliceBytes), LongIn{Render: true, End: 3, MaxSec: 4}); err != nil || math.Abs(v.Seconds-3) > 0.2 {
		t.Fatalf("3 s kept of 8, 4 at most: %v %+v", err, v)
	}
	v.Close()
	_, err = Local{}.Long(ctx, slices(t, webm, SliceBytes), LongIn{Render: true, End: 7.5, MaxSec: 4})
	if e := AsError(err); e == nil || e.Code != CodeLong {
		t.Fatalf("7.5 s kept, 4 at most: %v", err)
	}
}

// slowPiece gives a byte at a time, and says when it is read after it was closed.
type slowPiece struct {
	mu     sync.Mutex
	closed bool
	late   bool
}

func (s *slowPiece) Read(p []byte) (int, error) {
	time.Sleep(time.Microsecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		s.late = true
	}
	p[0] = 'x'
	return 1, nil
}

func (s *slowPiece) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

// B49-9: the body of a request is closed while the request still reads it.
// The reading panicked, in a goroutine of the transport, and the worker was gone.
func TestReviewR12B7PiecesClosedWhileRead(t *testing.T) {
	for range 200 {
		opened := 0
		slow := &slowPiece{}
		open := func() (io.ReadCloser, error) { opened++; return slow, nil }
		r := Pieces([]Piece{{Size: 1 << 20, Open: open}, {Size: 1 << 20, Open: open}})
		done := make(chan error)
		go func() {
			_, err := io.Copy(io.Discard, r)
			done <- err
		}()
		time.Sleep(20 * time.Microsecond)
		r.Close()
		if err := <-done; !errors.Is(err, errShut) {
			t.Fatalf("read on after it was closed: %v", err)
		}
		if slow.late || opened > 1 {
			t.Fatalf("a piece was read after it was closed (%v), %d opened", slow.late, opened)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// B49-10: a file not recorded to its end is said to be broken, once it was
// drawn again and still is not what it says; it was tried five times over.
func TestReviewR12B7FileCutShort(t *testing.T) {
	needFFmpeg(t)
	ctx := context.Background()
	whole := segment(t, 0, 12, "640x360", "-b:v", "800k", "-g", "30")
	b, err := os.ReadFile(whole)
	if err != nil {
		t.Fatal(err)
	}
	half := t.TempDir() + "/half.mp4"
	if err := os.WriteFile(half, b[:len(b)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	// it may be copied as it is, so that is tried first; it goes to be drawn again
	_, err = remote(t).Long(ctx, slices(t, half, SliceBytes), LongIn{})
	if e := AsError(err); e == nil || e.Code != CodeRender {
		t.Fatalf("copied: %v", err)
	}
	_, err = remote(t).Long(ctx, slices(t, half, SliceBytes), LongIn{Render: true})
	if e := AsError(err); e == nil || e.Code != CodeBad {
		t.Fatalf("drawn again: %v", err)
	}
	// the whole one is fine either way
	v, err := Local{}.Long(ctx, slices(t, whole, SliceBytes), LongIn{Render: true})
	if err != nil || math.Abs(v.Seconds-12) > 0.1 {
		t.Fatalf("the whole file: %v %+v", err, v)
	}
	v.Close()
}

// middle is the colour in the middle of a video's first picture, as a player
// that goes by what the file says shows it.
func middle(t *testing.T, path string) [3]int {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-i", path, "-frames:v", "1", "-vf", "zscale=m=gbr:r=pc,format=gbrp", "-f", "image2pipe", "-c:v", "png", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := m.At(m.Bounds().Dx()/2, m.Bounds().Dy()/2).RGBA()
	return [3]int{int(r >> 8), int(g >> 8), int(bl >> 8)}
}

// B49-20: a red stays that red, whichever way the file wrote its colours.
func TestReviewR12B7ColoursStay(t *testing.T) {
	needFFmpeg(t)
	want := [3]int{192, 32, 32}
	for _, x := range []struct{ name, size, matrix, tag, rng string }{
		{"a small one, the old way", "640x360", "smpte170m", "smpte170m", "tv"},
		{"a large one, the old way", "1280x720", "smpte170m", "smpte170m", "tv"},
		{"a small one, HD's way", "640x360", "bt709", "bt709", "tv"},
		{"a small one that does not say", "640x360", "smpte170m", "", "tv"},
		{"a large one that does not say", "1280x720", "bt709", "", "tv"},
		{"the full range", "640x360", "bt709", "bt709", "pc"},
	} {
		args := []string{"-f", "lavfi", "-i", "color=c=0xC02020:s=" + x.size + ":r=30:d=1", "-vf",
			"scale=out_color_matrix=" + x.matrix + ":out_range=" + x.rng + ",format=yuv420p", "-c:v", "libx264", "-qp", "8"}
		if x.tag != "" {
			args = append(args, "-colorspace", x.tag, "-color_primaries", "bt709", "-color_trc", "bt709")
		} else {
			args = append(args, "-colorspace", "unknown")
		}
		args = append(args, "-color_range", x.rng)
		file := ff(t, append(args, "a.mp4")...)
		v, err := Local{}.Long(context.Background(), slices(t, file, SliceBytes), LongIn{Render: true, Start: 0.1})
		if err != nil {
			t.Fatalf("%s: %v", x.name, err)
		}
		c := saved(t, v)
		got := middle(t, c.path)
		if c.v.matrix != "bt709" {
			t.Fatalf("%s: marked %q", x.name, c.v.matrix)
		}
		for i := range got {
			if d := got[i] - want[i]; d < -4 || d > 4 {
				t.Errorf("%s: %v came out of %v", x.name, got, want)
				break
			}
		}
	}
}
