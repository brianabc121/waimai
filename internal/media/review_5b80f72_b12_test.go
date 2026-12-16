package media

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Review 5b80f72, batch 12: the media container.

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
}

func ffmpegFile(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	if b, err := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-y"}, args...), out)...).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make %s: %v %s", name, err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// B33-8: the moment of the still within the GIF's last frame picks that
// frame; before, no frame started at or after it and the GIF failed.
func TestStickerStillInLastFrame(t *testing.T) {
	needFFmpeg(t)
	gif := ffmpegFile(t, "s.gif", "-f", "lavfi", "-i", "testsrc=size=200x200:rate=10", "-t", "2")
	m, err := Local{}.Sticker(context.Background(), "gif", gif, 1950)
	if err != nil || len(m.Problems) != 0 {
		t.Fatalf("a still in the last frame: %v %+v", err, m.Problems)
	}
	still := false
	for _, f := range m.Files {
		still = still || (f.Role == "still" && len(f.Data) > 0)
	}
	if !still || m.PHash == 0 {
		t.Fatalf("the still and its hash: %v %d", still, m.PHash)
	}
}

// B33-4: through the container, a picture too large is the size problem
// the page shows, not a server error.
func TestRemoteStickerTooLarge(t *testing.T) {
	needFFmpeg(t)
	png := ffmpegFile(t, "big.png", "-f", "lavfi", "-i", "testsrc=size=1200x1200", "-frames:v", "1")
	m, err := remote(t).Sticker(context.Background(), "static", png, 0)
	if err != nil {
		t.Fatalf("a large picture through the container: %v", err)
	}
	if m.W != 1200 || len(m.Problems) == 0 || !strings.Contains(m.Problems[0], "1200") || len(m.Files) != 0 {
		t.Fatalf("its problem: %+v", m)
	}
}

// B33-5: the container is asked on the server's own behalf: a request that
// was given up does not make it "without ffmpeg" for a minute.
func TestRemoteHealthNotTheRequests(t *testing.T) {
	needFFmpeg(t)
	r := remote(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if !r.Recordings(gone) {
		t.Fatal("a request that left made the container answer no")
	}
	if r.Documents(context.Background()) != (Local{}).Documents(context.Background()) {
		t.Fatal("the documents answer is the container's")
	}
	// one that cannot be reached is asked again after a few seconds
	down := NewRemote("http://127.0.0.1:1")
	if down.Recordings(context.Background()) {
		t.Fatal("nothing answers there")
	}
	down.mu.Lock()
	again := time.Until(down.checked.Add(time.Minute))
	down.mu.Unlock()
	if again > healthRetry {
		t.Fatalf("asked again in %v", again)
	}
}

// B33-7: a video that waits too long for its turn is answered "busy" (and
// tried again by its job), not left to run past what the caller waits.
func TestVideoWaitsBounded(t *testing.T) {
	ch := make(chan struct{}, 1)
	ch <- struct{}{}
	if _, err := slotWithin(context.Background(), ch, 20*time.Millisecond); !errors.Is(err, errBusy) || AsError(err) != nil {
		t.Fatalf("a full slot: %v", err)
	}
	<-ch
	done, err := slotWithin(context.Background(), ch, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	done()
}
