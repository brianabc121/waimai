package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/media"
)

// docs/SECURITY_DESIGN.md Q18: with MEDIA_URL the uploaded spreadsheets are
// read by the media container, not in this process; a file that is no sheet
// is the sender's mistake, a container that is down is not.
func TestMediaContainer(t *testing.T) {
	need(t)
	ctx := context.Background()
	var calls atomic.Int32
	h := media.Handler(media.Local{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	a := settingsApp(t, config.Config{MediaURL: srv.URL})

	b, err := app.UITextsSheet("th", []app.UIRow{{Key: "me.title", Zh: "我的", En: "Me", Text: "ของฉัน"}})
	noErr(t, err)
	e, err := a.ReadUITextsSheet(ctx, "th", b)
	noErr(t, err)
	if len(e) != 1 || e[0].Key != "me.title" || e[0].Text != "ของฉัน" {
		t.Fatalf("read by the container: %v", e)
	}
	if calls.Load() != 1 {
		t.Fatalf("the container was asked %d times", calls.Load())
	}

	_, err = a.ReadUITextsSheet(ctx, "th", []byte("PK\x03\x04 not really a workbook"))
	wantCode(t, err, "VALIDATION")

	srv.Close()
	_, err = a.ReadUITextsSheet(ctx, "th", b)
	if err == nil {
		t.Fatal("read with the container down: in this process?")
	}
	if ae, ok := err.(*app.Error); ok && ae.Code == "VALIDATION" {
		t.Fatalf("the container being down is not the sender's mistake: %v", err)
	}
}
