package media

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The training videos and PDFs (docs/TRAINING_DESIGN.md §12), here and behind
// the server.

// samplePDF is a PDF of n pages, each saying its number.
func samplePDF(n int) []byte {
	var b bytes.Buffer
	offsets := []int{}
	obj := func(s string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	b.WriteString("%PDF-1.4\n")
	kids := []string{}
	for i := 0; i < n; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*i))
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := 0; i < n; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>", 5+2*i))
		text := fmt.Sprintf("BT /F1 48 Tf 100 200 Td (%d) Tj ET", i+1)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

func TestTrainingPDF(t *testing.T) {
	if !(Local{}).Documents(context.Background()) {
		t.Skip("poppler (pdftoppm, pdfinfo) is not installed")
	}
	ctx := context.Background()
	pdf := samplePDF(5)
	for name, w := range map[string]Worker{"local": Local{}, "remote": remote(t)} {
		if !w.Documents(ctx) {
			t.Fatalf("%s: says it cannot draw PDFs", name)
		}
		p, err := w.PDF(ctx, bytes.NewReader(pdf), 3)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Count != 5 || len(p.Files) != 3 {
			t.Fatalf("%s: %d pages, %d drawn", name, p.Count, len(p.Files))
		}
		for _, f := range p.Files {
			b, err := os.ReadFile(f)
			if err != nil || len(b) < 100 || b[0] != 0xFF || b[1] != 0xD8 {
				t.Fatalf("%s: page %s is not a JPEG: %v", name, f, err)
			}
		}
		dir := p.Dir
		p.Done()
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("%s: the pictures were left behind", name)
		}
		_, err = w.PDF(ctx, strings.NewReader("hello, not a PDF"), 3)
		if e := AsError(err); e == nil || e.Code != CodeBad {
			t.Fatalf("%s: a text file: %v", name, err)
		}
	}
}

func TestTrainingVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	dir := t.TempDir()
	src := filepath.Join(dir, "in.mp4")
	// a portrait phone video, larger than 720p
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=1080x1920:rate=15", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "4", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "-shortest", src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make the sample: %v %s", err, b)
	}
	in, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string]Worker{"local": Local{}, "remote": remote(t)} {
		v, err := w.Video(ctx, bytes.NewReader(in), 60)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v.Seconds != 4 || v.Width != 720 || v.Height != 1280 || v.Size < 1000 || len(v.Poster) < 100 {
			t.Fatalf("%s: %+v", name, v)
		}
		head := make([]byte, 12)
		if _, err := io.ReadFull(v.File, head); err != nil || string(head[4:8]) != "ftyp" {
			t.Fatalf("%s: not an MP4: %v", name, err)
		}
		path := v.File.Name()
		v.Done()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s: the video was left behind", name)
		}
		// too long for what was asked
		_, err = w.Video(ctx, bytes.NewReader(in), 1)
		if e := AsError(err); e == nil || e.Code != CodeLong {
			t.Fatalf("%s: a video too long: %v", name, err)
		}
		_, err = w.Video(ctx, strings.NewReader("not a video at all"), 60)
		if e := AsError(err); e == nil || e.Code != CodeBad {
			t.Fatalf("%s: a text file: %v", name, err)
		}
	}
}
