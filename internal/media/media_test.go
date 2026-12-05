package media

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// The media worker, here and behind its server (docs/SECURITY_DESIGN.md Q18).

func book(t *testing.T, rows ...[]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Sheet1", cell, &r); err != nil {
			t.Fatal(err)
		}
	}
	var b bytes.Buffer
	if err := f.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func remote(t *testing.T) *Remote {
	srv := httptest.NewServer(Handler(Local{}))
	t.Cleanup(srv.Close)
	return NewRemote(srv.URL)
}

func TestSheet(t *testing.T) {
	ctx := context.Background()
	b := book(t, []any{"编号", "名称", "价格"}, []any{"A1", "牛肉面", 12.5}, []any{}, []any{"A2", "汤", 0.1 + 0.2})
	for name, w := range map[string]Worker{"local": Local{}, "remote": remote(t)} {
		rows, err := w.Sheet(ctx, b, true)
		if err != nil || len(rows) != 4 || rows[1][1] != "牛肉面" || rows[1][2] != "12.5" || len(rows[2]) != 0 || rows[3][0] != "A2" {
			t.Fatalf("%s: %q %v", name, rows, err)
		}
		_, err = w.Sheet(ctx, []byte("name,price\n"), true)
		if e := AsError(err); e == nil || e.Code != CodeNotSheet || !strings.Contains(e.Msg, "spreadsheet") {
			t.Fatalf("%s: a text file: %v", name, err)
		}
	}
}

func TestRemoteChecksAnswers(t *testing.T) {
	ctx := context.Background()
	// a container taken over answers anything: it is not believed
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/transcode":
			w.Header().Set("X-Media-Seconds", "3")
			_, _ = w.Write([]byte("<html><script>alert(1)</script>"))
		case "/sheet":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"rows":[`+strings.Repeat(`["x"],`, SheetMaxRows)+`["x"]]}`)
		case "/sticker":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"Files":[{"Role":"send","Mime":"text/html","Data":"PGh0bWw+","W":10,"H":10,"Ext":".html"}]}`)
		case "/health":
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(bad.Close)
	r := NewRemote(bad.URL)
	if _, err := r.Transcode(ctx, "voice", []byte("OggS....")); err == nil || AsError(err) != nil {
		t.Fatalf("not a recording: %v", err)
	}
	if _, err := r.Sheet(ctx, []byte("x"), true); err == nil {
		t.Fatal("more rows than a sheet may have")
	}
	if _, err := r.Sticker(ctx, "gif", []byte("GIF89a"), 0); err == nil {
		t.Fatal("a page as a sticker's file")
	}
	if r.Recordings(ctx) {
		t.Fatal("a container that does not answer has no ffmpeg")
	}
	// an unknown kind is never sent
	if _, err := r.Transcode(ctx, "../../etc", nil); err != errKind {
		t.Fatalf("kind: %v", err)
	}
}

// TestTranscodeRemote: a recording through the container, and one that is not.
func TestTranscodeRemote(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ctx := context.Background()
	r := remote(t)
	if !r.Recordings(ctx) {
		t.Fatal("the container has ffmpeg")
	}
	_, err := r.Transcode(ctx, "voice", []byte("OggS not really"))
	if e := AsError(err); e == nil || e.Code != CodeBad {
		t.Fatalf("a broken file: %v", err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "v.webm")
	cmd := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=15", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "2", "-c:v", "libvpx", "-c:a", "libopus", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make the sample: %v %s", err, b)
	}
	in, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := r.Transcode(ctx, "video", in)
	if err != nil || rec.Seconds != 2 || string(rec.Content[4:8]) != "ftyp" || rec.Poster[0] != 0xFF {
		t.Fatalf("the video: %v %+v", err, rec)
	}
	voice, err := r.Transcode(ctx, "voice", in)
	if err != nil || voice.Poster != nil || voice.Seconds != 2 {
		t.Fatalf("the voice: %v %+v", err, voice)
	}
	// a sticker: a still picture is not a GIF
	png := filepath.Join(dir, "s.png")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=200x200", "-frames:v", "1", png).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make the picture: %v %s", err, b)
	}
	pic, _ := os.ReadFile(png)
	m, err := r.Sticker(ctx, "static", pic, 0)
	if err != nil || len(m.Problems) != 0 || len(m.Files) != 1 || m.Files[0].Mime != "image/webp" || m.W != 200 {
		t.Fatalf("a sticker: %v %+v", err, m)
	}
	if m, err = r.Sticker(ctx, "gif", pic, 0); err != nil || len(m.Problems) == 0 {
		t.Fatalf("a still as a GIF: %v %+v", err, m)
	}
}

// MEDIA_URL is an http address of a host and nothing more; anything else is
// no container at all, and nothing is sent.
func TestMediaBase(t *testing.T) {
	for raw, want := range map[string]string{
		"http://media:8090":          "http://media:8090",
		" http://media:8090/ ":       "http://media:8090",
		"https://10.0.0.5:8090":      "https://10.0.0.5:8090",
		"http://127.0.0.1:8092":      "http://127.0.0.1:8092",
		"media:8090":                 "",
		"ftp://media:8090":           "",
		"http://user:pw@media:8090":  "",
		"http://media:8090/x":        "",
		"http://media:8090/?to=evil": "",
		"http://":                    "",
	} {
		if got := mediaBase(raw); got != want {
			t.Errorf("%q: %q, want %q", raw, got, want)
		}
	}
	r := NewRemote("media:8090")
	if r.Recordings(context.Background()) {
		t.Fatal("no container: no recordings")
	}
	if _, err := r.Sheet(context.Background(), []byte("x"), false); err == nil || !strings.Contains(err.Error(), "MEDIA_URL") {
		t.Fatalf("no container: %v", err)
	}
}
