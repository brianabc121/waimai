package storage

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func httpPut(t *testing.T, address, mime string, body []byte) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, address, bytes.NewReader(body))
	req.Header.Set("Content-Type", mime)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// endOfObject: both stores read the whole object for max 0, and nothing (no
// error) from the end of an object on or from an empty one, as the interface
// says (review 5b80f72 B33-12, B33-13).
func endOfObject(t *testing.T, s Store, b Bucket, key string, body []byte) {
	t.Helper()
	ctx := context.Background()
	if got, err := s.Get(ctx, b, key, 0, ""); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("get with no limit %q %v", got, err)
	}
	if got, err := s.GetRange(ctx, b, key, int64(len(body)), 5); err != nil || len(got) != 0 {
		t.Fatalf("a range from the end %q %v", got, err)
	}
	if got, err := s.GetRange(ctx, b, key, int64(len(body))+10, 5); err != nil || len(got) != 0 {
		t.Fatalf("a range after the end %q %v", got, err)
	}
	if err := s.Put(ctx, b, key+"-empty", "image/jpeg", "", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(ctx, b, key+"-empty", 5, ""); err != nil || len(got) != 0 {
		t.Fatalf("get of an empty object %q %v", got, err)
	}
	if got, err := s.GetRange(ctx, b, key+"-empty", 0, 5); err != nil || len(got) != 0 {
		t.Fatalf("a range of an empty object %q %v", got, err)
	}
	if err := s.Delete(ctx, b, key+"-empty"); err != nil {
		t.Fatal(err)
	}
}

func TestS3(t *testing.T) {
	s := ForTest(t)
	ctx := context.Background()
	body := []byte("hello object store")

	// A ticket is for one size and one type.
	address, headers, err := s.PresignPut(ctx, Private, "tmp/a", "image/jpeg", int64(len(body)), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if headers["Content-Type"] != "image/jpeg" {
		t.Fatalf("headers %v", headers)
	}
	if code := httpPut(t, address, "image/jpeg", append(append([]byte{}, body...), '!')); code/100 == 2 {
		t.Fatal("a larger file was accepted")
	}
	if code := httpPut(t, address, "image/jpeg", body[:5]); code/100 == 2 {
		t.Fatal("a smaller file was accepted")
	}
	if code := httpPut(t, address, "text/html", body); code/100 == 2 {
		t.Fatal("another type was accepted")
	}
	if _, err := s.Head(ctx, Private, "tmp/a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing should be there yet: %v", err)
	}
	if code := httpPut(t, address, "image/jpeg", body); code/100 != 2 {
		t.Fatalf("the right file was refused: %d", code)
	}
	// An expired ticket is refused.
	old, _, err := s.PresignPut(ctx, Private, "tmp/old", "image/jpeg", int64(len(body)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if code := httpPut(t, old, "image/jpeg", body); code/100 == 2 {
		t.Fatal("an expired ticket was accepted")
	}

	info, err := s.Head(ctx, Private, "tmp/a")
	if err != nil || info.Size != int64(len(body)) || info.ContentType != "image/jpeg" || info.ETag == "" {
		t.Fatalf("head %+v %v", info, err)
	}
	if got, err := s.Get(ctx, Private, "tmp/a", 5, ""); err != nil || string(got) != "hello" {
		t.Fatalf("get %q %v", got, err)
	}
	if got, err := s.Get(ctx, Private, "tmp/a", 5, info.ETag); err != nil || string(got) != "hello" {
		t.Fatalf("get of the version looked at %q %v", got, err)
	}
	if _, err := s.Get(ctx, Private, "tmp/none", 5, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get of nothing: %v", err)
	}
	// a piece from the middle, and the end (a sealed file of a conversation, file_seal.go)
	if got, err := s.GetRange(ctx, Private, "tmp/a", 6, 6); err != nil || string(got) != "object" {
		t.Fatalf("a range %q %v", got, err)
	}
	if got, err := s.GetRange(ctx, Private, "tmp/a", 13, 100); err != nil || string(got) != "store" {
		t.Fatalf("a range to the end %q %v", got, err)
	}
	if _, err := s.GetRange(ctx, Private, "tmp/none", 0, 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a range of nothing: %v", err)
	}
	endOfObject(t, s, Private, "tmp/a", body)
	// Another version is refused (codex review 979ad91 M9).
	other := "0123456789abcdef0123456789abcdef"
	if _, err := s.Get(ctx, Private, "tmp/a", 5, other); !errors.Is(err, ErrChanged) {
		t.Fatalf("get of another version: %v", err)
	}
	if err := s.Copy(ctx, Private, "tmp/a", Public, "p/x.jpg", "image/jpeg", "", other); !errors.Is(err, ErrChanged) {
		t.Fatalf("copy of another version: %v", err)
	}

	// The copy carries the type and the caching set here.
	if err := s.Copy(ctx, Private, "tmp/a", Public, "p/a.jpg", "image/jpeg", "public, max-age=31536000, immutable", info.ETag); err != nil {
		t.Fatal(err)
	}
	if err := s.Copy(ctx, Private, "tmp/none", Public, "p/b.jpg", "image/jpeg", "", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("copy of nothing: %v", err)
	}
	res, err := http.Get(s.PublicURL("p/a.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("public read: %d %v", res.StatusCode, res.Header)
	}
	// The private bucket answers only to a signature.
	signed, err := s.PresignGet(ctx, Private, "tmp/a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := http.Get(signed); res == nil || res.StatusCode != 200 {
		t.Fatal("signed read refused")
	}
	if res, _ := http.Get(s.cfg.Endpoint + "/" + s.cfg.PrivateBucket + "/tmp/a"); res == nil || res.StatusCode/100 == 2 {
		t.Fatal("the private bucket was read without a signature")
	}

	if err := s.Put(ctx, Public, "p/c.jpg", "image/jpeg", "", body); err != nil {
		t.Fatal(err)
	}
	var keys []string
	if err := s.List(ctx, Public, "p/", func(o Object) bool { keys = append(keys, o.Key); return true }); err != nil || len(keys) != 2 {
		t.Fatalf("list %v %v", keys, err)
	}
	if err := s.Delete(ctx, Private, "tmp/a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, Private, "tmp/a"); err != nil {
		t.Fatalf("deleting twice: %v", err)
	}

	// Setting the buckets up, and reading the settings back.
	cors := true
	if got, err := s.CORSOrigins(ctx); errors.Is(err, ErrNoCORS) {
		cors = false // MinIO
	} else if err != nil || len(got) != 0 {
		t.Fatalf("cors before setup: %v %v", got, err)
	}
	if days, err := s.Lifetimes(ctx); err != nil || len(days) != 0 {
		t.Fatalf("lifetimes before setup: %v %v", days, err)
	}
	if err := s.Setup(ctx, []string{"https://order.example.com", "https://*.example.com"}); err != nil {
		t.Fatal(err)
	}
	if days, err := s.Lifetimes(ctx); err != nil || days[TmpPrefix] != TmpDays || days[TrashPrefix] != TrashDays {
		t.Fatalf("lifetimes after setup: %v %v", days, err)
	}
	// MinIO takes no rule per bucket and answers none; R2 and S3 keep it.
	if got, err := s.CORSOrigins(ctx); cors && (err != nil || (len(got) != 0 && (len(got) != 2 || got[0] != "https://order.example.com"))) {
		t.Fatalf("cors after setup: %v %v", got, err)
	}
}

func TestConfig(t *testing.T) {
	c := Config{Provider: "R2", Endpoint: "8f3c21d0a7b94e6f9d2a5c1e7b604a13", AccessKeyID: "k", SecretKey: "s",
		PublicBucket: "a", PrivateBucket: "b", CDNBase: "https://img.example.com/"}.Normalize()
	if c.Endpoint != "https://8f3c21d0a7b94e6f9d2a5c1e7b604a13.r2.cloudflarestorage.com" || c.Region != "auto" || c.CDNBase != "https://img.example.com" {
		t.Fatalf("%+v", c)
	}
	if msg := c.Check(); msg != "" {
		t.Fatal(msg)
	}
	c.PrivateBucket = "a"
	if c.Check() == "" {
		t.Fatal("one bucket for both should be refused")
	}
	c.PrivateBucket, c.CDNBase = "b", "img.example.com"
	if c.Check() == "" {
		t.Fatal("a public domain without https:// should be refused")
	}
	if (Config{}).Normalize().Check() == "" {
		t.Fatal("an empty configuration should be refused")
	}
}

// L59: without a provider an R2 account id still means R2, and any other
// endpoint is left as it is (MinIO was made an R2 address).
func TestReviewConfigWithoutProvider(t *testing.T) {
	for in, want := range map[string][3]string{
		"8f3c21d0a7b94e6f9d2a5c1e7b604a13":                                  {"r2", "https://8f3c21d0a7b94e6f9d2a5c1e7b604a13.r2.cloudflarestorage.com", "auto"},
		"https://8f3c21d0a7b94e6f9d2a5c1e7b604a13.r2.cloudflarestorage.com": {"r2", "https://8f3c21d0a7b94e6f9d2a5c1e7b604a13.r2.cloudflarestorage.com", "auto"},
		"http://minio:9000": {"other", "http://minio:9000", "us-east-1"},
		"minio:9000":        {"other", "https://minio:9000", "us-east-1"},
		"localhost":         {"other", "https://localhost", "us-east-1"},
		"https://s3.ap-southeast-1.amazonaws.com": {"other", "https://s3.ap-southeast-1.amazonaws.com", "us-east-1"},
	} {
		c := Config{Endpoint: in}.Normalize()
		if got := [3]string{c.Provider, c.Endpoint, c.Region}; got != want {
			t.Errorf("%s: %v, want %v", in, got, want)
		}
	}
	if c := (Config{Provider: "minio", Endpoint: "minio"}).Normalize(); c.Endpoint != "https://minio" {
		t.Errorf("minio: %s", c.Endpoint)
	}
}

func TestMem(t *testing.T) {
	m := NewMem()
	defer m.Close()
	ctx := context.Background()
	body := []byte("abc")
	address, _, _ := m.PresignPut(ctx, Private, "tmp/x", "image/jpeg", 3, time.Minute)
	if httpPut(t, address, "image/jpeg", []byte("abcd"))/100 == 2 || httpPut(t, address, "text/html", body)/100 == 2 {
		t.Fatal("the wrong size or type was accepted")
	}
	if httpPut(t, address, "image/jpeg", body)/100 != 2 || !m.Has(Private, "tmp/x") {
		t.Fatal("the right file was refused")
	}
	// The version looked at, or ErrChanged.
	info, err := m.Head(ctx, Private, "tmp/x")
	if err != nil || info.ETag == "" {
		t.Fatalf("head %+v %v", info, err)
	}
	if got, err := m.Get(ctx, Private, "tmp/x", 0, info.ETag); err != nil || string(got) != "abc" {
		t.Fatalf("get %q %v", got, err)
	}
	if got, err := m.GetRange(ctx, Private, "tmp/x", 1, 5); err != nil || string(got) != "bc" {
		t.Fatalf("a range %q %v", got, err)
	}
	endOfObject(t, m, Private, "tmp/x", body)
	if httpPut(t, address, "image/jpeg", []byte("xyz"))/100 != 2 {
		t.Fatal("putting again was refused")
	}
	if _, err := m.Get(ctx, Private, "tmp/x", 0, info.ETag); !errors.Is(err, ErrChanged) {
		t.Fatalf("get of the old version: %v", err)
	}
	if err := m.Copy(ctx, Private, "tmp/x", Public, "p/x", "image/jpeg", "", info.ETag); !errors.Is(err, ErrChanged) {
		t.Fatalf("copy of the old version: %v", err)
	}
	m.Now = func() time.Time { return time.Now().Add(time.Hour) }
	if httpPut(t, address, "image/jpeg", body)/100 == 2 {
		t.Fatal("an expired ticket was accepted")
	}
}
