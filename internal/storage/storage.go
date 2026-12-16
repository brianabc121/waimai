// Package storage keeps files in an S3-compatible object store (Cloudflare
// R2, Amazon S3, Aliyun OSS, MinIO): docs/OBJECT_STORAGE_DESIGN.md.
//
// There are two buckets. The public one is served by a CDN under its own
// domain; the private one is never public, and also holds what was just
// uploaded and not yet checked (tmp/) and what was thrown away (trash/).
package storage

import (
	"context"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/safeurl"
)

// Bucket names one of the two buckets.
type Bucket string

const (
	Public  Bucket = "public"
	Private Bucket = "private"
)

// Prefixes with a lifetime: the store itself deletes what is under them
// (Setup sets the rules), so rubbish does not pile up when the worker is down.
const (
	TmpPrefix   = "tmp/"
	TrashPrefix = "trash/"
	TmpDays     = 1
	TrashDays   = 30
)

// ErrNotFound: there is no such object.
var ErrNotFound = errors.New("storage: no such object")

// ErrChanged: the object is no longer the version asked for (its ETag).
var ErrChanged = errors.New("storage: the object changed")

// Info is what the store knows of an object.
type Info struct {
	Size        int64
	ContentType string
	Modified    time.Time
	// ETag names this version of the object: Get and Copy can ask for it.
	ETag string
}

// Object is one entry of a listing.
type Object struct {
	Key      string
	Size     int64
	Modified time.Time
}

// Store is an object store with a public and a private bucket.
type Store interface {
	// PresignPut answers an address a browser may PUT one file to until ttl
	// passes, and the headers it must send. The type and the size are part of
	// the signature: a file of another type or size is refused by the store.
	PresignPut(ctx context.Context, b Bucket, key, mime string, size int64, ttl time.Duration) (string, map[string]string, error)
	// PresignGet answers an address that reads a private object until ttl passes.
	PresignGet(ctx context.Context, b Bucket, key string, ttl time.Duration) (string, error)
	Head(ctx context.Context, b Bucket, key string) (Info, error)
	// Get reads at most max bytes from the start of the object (max 0: all
	// of it). With match (an ETag from Head) it reads that version only,
	// else ErrChanged.
	Get(ctx context.Context, b Bucket, key string, max int64, match string) ([]byte, error)
	// GetRange reads n bytes from off (fewer at the end of the object, none
	// from the end on): a piece of a sealed file of a conversation, read
	// through this server.
	GetRange(ctx context.Context, b Bucket, key string, off, n int64) ([]byte, error)
	Put(ctx context.Context, b Bucket, key, mime, cacheControl string, body []byte) error
	// Open reads a whole object as it comes, for files too large to hold in
	// memory (the videos of training manuals, docs/TRAINING_DESIGN.md §12).
	Open(ctx context.Context, b Bucket, key string) (io.ReadCloser, error)
	// PutReader stores size bytes read from body, as they come.
	PutReader(ctx context.Context, b Bucket, key, mime, cacheControl string, body io.Reader, size int64) error
	// Copy copies inside the store, without the bytes passing through here,
	// and sets the type and the caching of the copy. With match (an ETag
	// from Head) it copies that version only, else ErrChanged.
	Copy(ctx context.Context, from Bucket, fromKey string, to Bucket, toKey, mime, cacheControl, match string) error
	// Delete removes an object; one that is not there is not an error.
	Delete(ctx context.Context, b Bucket, key string) error
	// List calls fn for every object under prefix until it returns false.
	List(ctx context.Context, b Bucket, prefix string, fn func(Object) bool) error
	// PublicURL is the address customers read a public object from.
	PublicURL(key string) string
}

// Config is how to reach the store.
type Config struct {
	Provider      string // r2, s3, oss, minio or other
	Endpoint      string // https://<account>.r2.cloudflarestorage.com
	Region        string
	AccessKeyID   string
	SecretKey     string
	PublicBucket  string
	PrivateBucket string
	// CDNBase is the origin public objects are read from, https://img.example.com.
	CDNBase string
}

// Complete reports whether everything needed to reach the store is filled in.
func (c Config) Complete() bool {
	return c.Endpoint != "" && c.AccessKeyID != "" && c.SecretKey != "" && c.PublicBucket != "" && c.PrivateBucket != "" && c.CDNBase != ""
}

// r2Account is a Cloudflare account id, which stands for its R2 endpoint.
var r2Account = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// Normalize fills in what follows from the provider and tidies the addresses.
// An R2 endpoint may be given as the bare account id.
func (c Config) Normalize() Config {
	c.Provider = strings.ToLower(strings.TrimSpace(c.Provider))
	c.Endpoint = strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	c.CDNBase = strings.TrimRight(strings.TrimSpace(c.CDNBase), "/")
	// Without a provider, the endpoint says which: an R2 account id or
	// address is R2, anything else (minio:9000, an S3 address) is not
	// rewritten into one (review 58fcf7d L59).
	if c.Provider == "" {
		c.Provider = "other"
		if c.Endpoint == "" || r2Account.MatchString(c.Endpoint) || strings.Contains(c.Endpoint, ".r2.cloudflarestorage.com") {
			c.Provider = "r2"
		}
	}
	if c.Provider == "r2" && r2Account.MatchString(c.Endpoint) {
		c.Endpoint = "https://" + c.Endpoint + ".r2.cloudflarestorage.com"
	}
	if c.Endpoint != "" && !strings.Contains(c.Endpoint, "://") {
		c.Endpoint = "https://" + c.Endpoint
	}
	if c.Region == "" {
		if c.Provider == "r2" {
			c.Region = "auto"
		} else {
			c.Region = "us-east-1"
		}
	}
	return c
}

// Check says what is wrong with a configuration, "" when it can be used.
func (c Config) Check() string {
	if !c.Complete() {
		return "the endpoint, both keys, both buckets and the public domain are all needed"
	}
	if c.PublicBucket == c.PrivateBucket {
		return "the public and the private bucket must be two different buckets"
	}
	for _, a := range []string{c.Endpoint, c.CDNBase} {
		u, err := url.Parse(a)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" {
			return a + " is not an http(s) address"
		}
		// the keys and the private files go to it, the pages show its pictures:
		// https unless it is on this machine or network (docs/SECURITY_DESIGN.md SEC-13)
		if err := safeurl.HTTPS(a); err != nil {
			return a + " " + err.Error()
		}
	}
	return ""
}
