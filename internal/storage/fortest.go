package storage

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// These run against a real S3-compatible server (MinIO in CI):
//
//	TEST_S3_ENDPOINT=http://127.0.0.1:9000 TEST_S3_KEY=minioadmin TEST_S3_SECRET=minioadmin

// ForTest answers a store on the test server with two fresh buckets, the
// public one readable by anyone under CDNBase. It skips the test when no
// server is set.
func ForTest(t testing.TB) *S3 {
	t.Helper()
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT is not set")
	}
	id := fmt.Sprintf("%d", time.Now().UnixNano())
	cfg := Config{Provider: "minio", Endpoint: endpoint, AccessKeyID: os.Getenv("TEST_S3_KEY"), SecretKey: os.Getenv("TEST_S3_SECRET"),
		PublicBucket: "pub-" + id, PrivateBucket: "priv-" + id}
	cfg.CDNBase = endpoint + "/" + cfg.PublicBucket
	s, err := NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.CreateBuckets(ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, b := range []Bucket{Public, Private} {
			_ = s.List(ctx, b, "", func(o Object) bool { _ = s.Delete(ctx, b, o.Key); return true })
			_ = s.c.RemoveBucket(ctx, s.bucket(b))
		}
	})
	return s
}
