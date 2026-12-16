package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/cors"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/lifecycle"
)

// S3 is a Store on any S3-compatible service.
type S3 struct {
	cfg Config
	c   *minio.Client
}

// NewS3 does not talk to the service; the first call does.
func NewS3(cfg Config) (*S3, error) {
	cfg = cfg.Normalize()
	if msg := cfg.Check(); msg != "" {
		return nil, errors.New(msg)
	}
	u, _ := url.Parse(cfg.Endpoint)
	lookup := minio.BucketLookupPath
	if cfg.Provider == "oss" || cfg.Provider == "s3" {
		lookup = minio.BucketLookupDNS // Aliyun OSS takes nothing else
	}
	c, err := minio.New(u.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretKey, ""),
		Secure:       u.Scheme == "https",
		Region:       cfg.Region,
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, err
	}
	return &S3{cfg: cfg, c: c}, nil
}

func (s *S3) Config() Config { return s.cfg }

func (s *S3) bucket(b Bucket) string {
	if b == Public {
		return s.cfg.PublicBucket
	}
	return s.cfg.PrivateBucket
}

func notFound(err error) error {
	if err == nil {
		return nil
	}
	switch minio.ToErrorResponse(err).Code {
	case "NoSuchKey", "NotFound":
		return ErrNotFound
	case "PreconditionFailed":
		return ErrChanged
	}
	switch minio.ToErrorResponse(err).StatusCode {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusPreconditionFailed:
		return ErrChanged
	}
	return err
}

func (s *S3) PresignPut(ctx context.Context, b Bucket, key, mime string, size int64, ttl time.Duration) (string, map[string]string, error) {
	h := http.Header{}
	h.Set("Content-Type", mime)
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	u, err := s.c.PresignHeader(ctx, http.MethodPut, s.bucket(b), key, ttl, nil, h)
	if err != nil {
		return "", nil, err
	}
	// The browser sets Content-Length itself, from the file.
	return u.String(), map[string]string{"Content-Type": mime}, nil
}

func (s *S3) PresignGet(ctx context.Context, b Bucket, key string, ttl time.Duration) (string, error) {
	u, err := s.c.PresignedGetObject(ctx, s.bucket(b), key, ttl, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (s *S3) Head(ctx context.Context, b Bucket, key string) (Info, error) {
	st, err := s.c.StatObject(ctx, s.bucket(b), key, minio.StatObjectOptions{})
	if err != nil {
		return Info{}, notFound(err)
	}
	return Info{Size: st.Size, ContentType: st.ContentType, Modified: st.LastModified, ETag: st.ETag}, nil
}

func (s *S3) Get(ctx context.Context, b Bucket, key string, max int64, match string) ([]byte, error) {
	opts := minio.GetObjectOptions{}
	if max > 0 {
		_ = opts.SetRange(0, max-1)
	}
	if match != "" {
		if err := opts.SetMatchETag(match); err != nil {
			return nil, err
		}
	}
	o, err := s.c.GetObject(ctx, s.bucket(b), key, opts)
	if err != nil {
		return nil, notFound(err)
	}
	defer o.Close()
	// max 0 is the whole object, as Mem has it (review 5b80f72 B33-12)
	var r io.Reader = o
	if max > 0 {
		r = io.LimitReader(o, max)
	}
	body, err := io.ReadAll(r)
	if pastEnd(err) {
		// a range on an empty object: nothing there, as Mem says
		return []byte{}, nil
	}
	return body, notFound(err)
}

func (s *S3) GetRange(ctx context.Context, b Bucket, key string, off, n int64) ([]byte, error) {
	if n <= 0 {
		return []byte{}, nil
	}
	opts := minio.GetObjectOptions{}
	if err := opts.SetRange(off, off+n-1); err != nil {
		return nil, err
	}
	o, err := s.c.GetObject(ctx, s.bucket(b), key, opts)
	if err != nil {
		if pastEnd(err) {
			return []byte{}, nil
		}
		return nil, notFound(err)
	}
	defer o.Close()
	body, err := io.ReadAll(io.LimitReader(o, n))
	if pastEnd(err) {
		// From the end of the object on, the service answers 416; the
		// interface (and Mem) give back what is there: nothing
		// (review 5b80f72 B33-13).
		return []byte{}, nil
	}
	return body, notFound(err)
}

// pastEnd is the service's 416 for a range that starts at or after the end.
func pastEnd(err error) bool {
	return err != nil && minio.ToErrorResponse(err).Code == "InvalidRange"
}

func (s *S3) Put(ctx context.Context, b Bucket, key, mime, cacheControl string, body []byte) error {
	_, err := s.c.PutObject(ctx, s.bucket(b), key, bytes.NewReader(body), int64(len(body)),
		minio.PutObjectOptions{ContentType: mime, CacheControl: cacheControl})
	return err
}

func (s *S3) Open(ctx context.Context, b Bucket, key string) (io.ReadCloser, error) {
	o, err := s.c.GetObject(ctx, s.bucket(b), key, minio.GetObjectOptions{})
	if err != nil {
		return nil, notFound(err)
	}
	// GetObject asks nothing until the first read: a missing object is found here
	if _, err := o.Stat(); err != nil {
		o.Close()
		return nil, notFound(err)
	}
	return o, nil
}

func (s *S3) PutReader(ctx context.Context, b Bucket, key, mime, cacheControl string, body io.Reader, size int64) error {
	_, err := s.c.PutObject(ctx, s.bucket(b), key, body, size, minio.PutObjectOptions{ContentType: mime, CacheControl: cacheControl})
	return err
}

func (s *S3) Copy(ctx context.Context, from Bucket, fromKey string, to Bucket, toKey, mime, cacheControl, match string) error {
	meta := map[string]string{"Content-Type": mime}
	if cacheControl != "" {
		meta["Cache-Control"] = cacheControl
	}
	_, err := s.c.CopyObject(ctx,
		minio.CopyDestOptions{Bucket: s.bucket(to), Object: toKey, ReplaceMetadata: true, UserMetadata: meta},
		minio.CopySrcOptions{Bucket: s.bucket(from), Object: fromKey, MatchETag: match})
	return notFound(err)
}

func (s *S3) Delete(ctx context.Context, b Bucket, key string) error {
	return notFound(s.c.RemoveObject(ctx, s.bucket(b), key, minio.RemoveObjectOptions{}))
}

func (s *S3) List(ctx context.Context, b Bucket, prefix string, fn func(Object) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for o := range s.c.ListObjects(ctx, s.bucket(b), minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return o.Err
		}
		if !fn(Object{Key: o.Key, Size: o.Size, Modified: o.LastModified}) {
			return nil
		}
	}
	return nil
}

func (s *S3) PublicURL(key string) string { return s.cfg.CDNBase + "/" + key }

// ---- setting the buckets up, and checking them ----

// BucketExists reports whether the keys reach the bucket.
func (s *S3) BucketExists(ctx context.Context, b Bucket) (bool, error) {
	return s.c.BucketExists(ctx, s.bucket(b))
}

// OtherBuckets lists the buckets the keys can see besides the two in use. A
// key limited to the two buckets is usually not allowed to list at all.
func (s *S3) OtherBuckets(ctx context.Context) ([]string, error) {
	all, err := s.c.ListBuckets(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, b := range all {
		if b.Name != s.cfg.PublicBucket && b.Name != s.cfg.PrivateBucket {
			out = append(out, b.Name)
		}
	}
	return out, nil
}

// Setup lets browsers on the given origins PUT to the private bucket (where
// uploads land) and sets the lifetimes of tmp/ and trash/.
func (s *S3) Setup(ctx context.Context, origins []string) error {
	rules := cors.NewConfig([]cors.Rule{{
		AllowedOrigin: origins,
		AllowedMethod: []string{http.MethodPut},
		AllowedHeader: []string{"content-type"},
		ExposeHeader:  []string{"ETag"},
		MaxAgeSeconds: 3600,
	}})
	// MinIO has no rule per bucket (it lets every origin in); that is not a failure.
	if err := s.c.SetBucketCors(ctx, s.cfg.PrivateBucket, rules); err != nil && minio.ToErrorResponse(err).Code != "NotImplemented" {
		return err
	}
	lc := lifecycle.NewConfiguration()
	lc.Rules = []lifecycle.Rule{
		{ID: "waimai-tmp", Status: "Enabled", RuleFilter: lifecycle.Filter{Prefix: TmpPrefix},
			Expiration: lifecycle.Expiration{Days: TmpDays}},
		{ID: "waimai-trash", Status: "Enabled", RuleFilter: lifecycle.Filter{Prefix: TrashPrefix},
			Expiration: lifecycle.Expiration{Days: TrashDays}},
	}
	return s.c.SetBucketLifecycle(ctx, s.cfg.PrivateBucket, lc)
}

// ErrNoCORS: the service has no browser rule per bucket (MinIO).
var ErrNoCORS = errors.New("storage: this service has no CORS rule per bucket")

// CORSOrigins answers the origins that may PUT to the private bucket.
func (s *S3) CORSOrigins(ctx context.Context) ([]string, error) {
	cfg, err := s.c.GetBucketCors(ctx, s.cfg.PrivateBucket)
	if err != nil {
		switch minio.ToErrorResponse(err).Code {
		case "NoSuchCORSConfiguration":
			return nil, nil
		case "NotImplemented":
			return nil, ErrNoCORS
		}
		return nil, err
	}
	var out []string
	if cfg == nil {
		return nil, nil
	}
	for _, r := range cfg.CORSRules {
		for _, m := range r.AllowedMethod {
			if m == http.MethodPut {
				out = append(out, r.AllowedOrigin...)
			}
		}
	}
	return out, nil
}

// Lifetimes answers after how many days the store deletes what is under each
// prefix of the private bucket; a prefix without a rule is not in the map.
func (s *S3) Lifetimes(ctx context.Context) (map[string]int, error) {
	lc, err := s.c.GetBucketLifecycle(ctx, s.cfg.PrivateBucket)
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchLifecycleConfiguration" {
			return map[string]int{}, nil
		}
		return nil, err
	}
	out := map[string]int{}
	for _, r := range lc.Rules {
		if r.Status != "Enabled" || r.Expiration.Days == 0 {
			continue
		}
		p := r.RuleFilter.Prefix
		if p == "" {
			p = r.Prefix
		}
		if p == "" && !r.RuleFilter.And.IsEmpty() {
			p = r.RuleFilter.And.Prefix
		}
		out[p] = int(r.Expiration.Days)
	}
	return out, nil
}

// CreateBuckets makes the two buckets when they are not there, for a store
// of one's own (MinIO): at a provider the buckets are made in its dashboard.
// With anonymousRead the public bucket is readable by anyone at
// <endpoint>/<bucket>, which stands in for a CDN domain.
func (s *S3) CreateBuckets(ctx context.Context, anonymousRead bool) error {
	for _, b := range []string{s.cfg.PublicBucket, s.cfg.PrivateBucket} {
		ok, err := s.c.BucketExists(ctx, b)
		if err != nil {
			return err
		}
		if !ok {
			if err := s.c.MakeBucket(ctx, b, minio.MakeBucketOptions{Region: s.cfg.Region}); err != nil {
				return err
			}
		}
	}
	if !anonymousRead {
		return nil
	}
	return s.c.SetBucketPolicy(ctx, s.cfg.PublicBucket, `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},`+
		`"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::`+s.cfg.PublicBucket+`/*"]}]}`)
}
