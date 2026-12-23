package httpapi

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// The open API's door without a database (docs/OPEN_API_DESIGN.md §8).

func TestOpenRateBuckets(t *testing.T) {
	b := newRateBuckets()
	now := time.Unix(1_800_000_000, 0)
	// 10 a second, 20 at once: twenty go, the next waits a tenth of a second
	for i := 0; i < 20; i++ {
		ok, left, _, _ := b.take("k", 10, 20, now)
		if !ok || left != 19-i {
			t.Fatalf("call %d: ok %v left %d", i, ok, left)
		}
	}
	ok, left, wait, full := b.take("k", 10, 20, now)
	if ok || left != 0 || wait != 1 || full != 2 {
		t.Fatalf("21st: %v %d wait %d full %d", ok, left, wait, full)
	}
	// half a second later five more
	later := now.Add(500 * time.Millisecond)
	for i := 0; i < 5; i++ {
		if ok, _, _, _ := b.take("k", 10, 20, later); !ok {
			t.Fatalf("after half a second, call %d refused", i)
		}
	}
	if ok, _, _, _ := b.take("k", 10, 20, later); ok {
		t.Fatal("the sixth must wait")
	}
	// a lowered rule shrinks a full bucket at once
	b.take("small", 10, 20, now)
	if _, left, _, _ := b.take("small", 1, 2, now); left != 1 {
		t.Fatalf("lowered: %d left", left)
	}
	// a rate of nothing gives the burst once
	if ok, _, _, _ := b.take("z", 0, 1, now); !ok {
		t.Fatal("the first of a zero rate")
	}
	if ok, _, wait, _ := b.take("z", 0, 1, now.Add(10*time.Minute)); ok || wait != 3600 {
		t.Fatalf("zero rate refills: %v %d", ok, wait)
	}
}

func TestOpenAuthLockout(t *testing.T) {
	f := newAuthFails()
	now := time.Unix(1_800_000_000, 0)
	for i := 0; i < openAuthFails-1; i++ {
		f.add("1.2.3.4", now)
	}
	if f.locked("1.2.3.4", now) != 0 {
		t.Fatal("nine wrong keys do not lock")
	}
	// a minute later the count starts again
	f.add("1.2.3.4", now.Add(61*time.Second))
	if f.locked("1.2.3.4", now.Add(61*time.Second)) != 0 {
		t.Fatal("the minute before is forgotten")
	}
	for i := 0; i < openAuthFails; i++ {
		f.add("5.6.7.8", now)
	}
	if w := f.locked("5.6.7.8", now); w != 900 {
		t.Fatalf("locked for %d seconds", w)
	}
	if f.locked("5.6.7.8", now.Add(openAuthLock)) != 0 || f.locked("9.9.9.9", now) != 0 {
		t.Fatal("unlocked after 15 minutes, other addresses never")
	}
}

func TestOpenLatencyWindow(t *testing.T) {
	w := newLatencyWindow()
	now := time.Unix(1_800_000_000, 0)
	for i := 0; i < 19; i++ {
		w.observe(now, 3*time.Second)
	}
	if w.p95(now) != 0 {
		t.Fatal("fewer than 20 calls say nothing")
	}
	for i := 0; i < 81; i++ {
		w.observe(now, 20*time.Millisecond)
	}
	// 19 of 100 slow: the 95th is slow
	if p := w.p95(now); p != 5*time.Second {
		t.Fatalf("p95 %v", p)
	}
	for i := 0; i < 300; i++ {
		w.observe(now.Add(10*time.Second), 20*time.Millisecond)
	}
	if p := w.p95(now.Add(10 * time.Second)); p != 25*time.Millisecond {
		t.Fatalf("p95 after many fast ones %v", p)
	}
	// a minute on, the slow ones are gone
	if p := w.p95(now.Add(65 * time.Second)); p != 25*time.Millisecond {
		t.Fatalf("p95 a minute on %v", p)
	}
	if p := w.p95(now.Add(2 * time.Minute)); p != 0 {
		t.Fatalf("nothing lately: %v", p)
	}
}

// The open API waits for a slow minute only when enough calls were slow
// (评估 96a6f25 第 4 批): two slow ones among twenty were one caller's.
func TestEvalOpenBusyNeedsSlowCalls(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	w := newLatencyWindow()
	for i := 0; i < 19; i++ {
		w.observe(now, 20*time.Millisecond)
	}
	w.observe(now, 3*time.Second)
	w.observe(now, 3*time.Second)
	// 2 of 21 slow: the 95th percentile is slow, as before; that is not busy
	if p := w.p95(now); p != 5*time.Second {
		t.Fatalf("p95 %v", p)
	}
	if w.slowOver(now, time.Second) {
		t.Fatal("two slow calls among 21 made the open API wait")
	}
	// 9 slow: still not; the 10th makes it
	for i := 0; i < 7; i++ {
		w.observe(now, 1500*time.Millisecond)
	}
	if w.slowOver(now, time.Second) {
		t.Fatal("9 slow calls made it wait")
	}
	w.observe(now, 1500*time.Millisecond)
	if !w.slowOver(now, time.Second) {
		t.Fatal("10 slow calls of 29 did not")
	}
	// pushed orders wait for calls over 3 seconds only: 2 here (the bucket
	// to 2.5 s is under it)
	if w.slowOver(now, pushShedP95) {
		t.Fatal("pushes waited for calls of 1.5 s")
	}
	for i := 0; i < 8; i++ {
		w.observe(now, 4*time.Second)
	}
	if !w.slowOver(now, pushShedP95) {
		t.Fatal("10 calls over 3 s of 37: pushes wait too")
	}
	// many fast calls beside them: the percentile says it is not slow
	for i := 0; i < 400; i++ {
		w.observe(now, 20*time.Millisecond)
	}
	if w.slowOver(now, time.Second) {
		t.Fatal("18 slow calls of 437 are under 5%")
	}
	// a minute on they are gone
	if w.slowOver(now.Add(2*time.Minute), time.Second) {
		t.Fatal("slow a minute ago")
	}
}

func TestOpenCursor(t *testing.T) {
	at := time.Date(2026, 12, 15, 10, 0, 0, 123456000, time.UTC)
	no := "2026121510000012345"
	no += string(rune('0' + orderno.Check(no)))
	s := encodeCursor("u", &app.OpenCursor{At: at, No: no})
	c, err := decodeCursor("u", *s)
	if err != nil || !c.At.Equal(at) || c.No != no {
		t.Fatalf("round trip: %v %v", c, err)
	}
	// the order number, never the id (review 4985cb9 D-4): an id or a
	// number with its check digit wrong is not a cursor
	raw, _ := base64.RawURLEncoding.DecodeString(*s)
	if strings.Contains(string(raw), ":42") || !strings.HasSuffix(string(raw), ":"+no) {
		t.Fatalf("the cursor reads %q", raw)
	}
	wrong := no[:19] + string(rune('0'+(no[19]-'0'+1)%10))
	for _, bad := range []string{*s + "x", "bm9wZQ", "%%%",
		base64.RawURLEncoding.EncodeToString([]byte("u:1765792800123456:42")),
		base64.RawURLEncoding.EncodeToString([]byte("u:1765792800123456:" + wrong))} {
		if _, err := decodeCursor("u", bad); err == nil {
			t.Errorf("%q read as a cursor", bad)
		}
	}
	if _, err := decodeCursor("c", *s); err == nil {
		t.Error("a cursor of another list")
	}
	if c, err := decodeCursor("u", ""); c != nil || err != nil {
		t.Error("no cursor is the first page")
	}
	if encodeCursor("u", nil) != nil {
		t.Error("no next page, no cursor")
	}
}

func TestOpenSecondsToMidnight(t *testing.T) {
	// 23:00 in Manila is 15:00 UTC
	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	if s := secondsToMidnight("Asia/Manila", now); s != 3600 {
		t.Fatalf("Manila: %d", s)
	}
	if s := secondsToMidnight("nowhere", now); s != 9*3600 {
		t.Fatalf("unknown zone is UTC: %d", s)
	}
}

func TestOpenRunAtOnce(t *testing.T) {
	g := newOpenGate()
	r1, full := g.enter(7, 2, 3)
	r2, _ := g.enter(7, 2, 3)
	if full != "" || r1 == nil || r2 == nil {
		t.Fatal("two of the key at once")
	}
	if _, full := g.enter(7, 2, 3); full != "concurrent" {
		t.Fatalf("a third of the key: %q", full)
	}
	r3, _ := g.enter(8, 2, 3)
	if _, full := g.enter(9, 2, 3); full != "busy" {
		t.Fatalf("the whole open API: %q", full)
	}
	r1()
	if r, full := g.enter(7, 2, 3); full != "" {
		t.Fatalf("after one finished: %q", full)
	} else {
		r()
	}
	r2()
	r3()
	if g.total != 0 || len(g.running) != 0 {
		t.Fatalf("all finished: %d %v", g.total, g.running)
	}
}

// The Nginx door has the open API's own place and limit (§8.1 ①), and the
// delivery platforms' the same (§7).
func TestOpenNginx(t *testing.T) {
	conf, err := os.ReadFile("../../deploy/nginx.conf")
	if err != nil {
		t.Fatal(err)
	}
	s := string(conf)
	for _, want := range []string{"limit_req_zone $binary_remote_addr zone=open_api:10m rate=50r/s;",
		"location /open/ {", "limit_req zone=open_api burst=100 nodelay;", `proxy_set_header Cookie "";`} {
		if !strings.Contains(s, want) {
			t.Errorf("deploy/nginx.conf lacks %s", want)
		}
	}
	i := strings.Index(s, "location /platform/ {")
	if i < 0 {
		t.Fatal("deploy/nginx.conf lacks location /platform/")
	}
	block := s[i : i+strings.Index(s[i:], "}")]
	for _, want := range []string{"limit_req zone=open_api burst=100 nodelay;", `proxy_set_header Cookie "";`, "client_max_body_size 1m;"} {
		if !strings.Contains(block, want) {
			t.Errorf("location /platform/ lacks %s", want)
		}
	}
}
