package storage

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mem is a Store in memory, for tests. Its presigned addresses work: they
// lead to a small server that refuses what a real store refuses (another
// type, another size, an address past its time).
type Mem struct {
	mu   sync.Mutex
	objs map[string]memObj
	srv  *httptest.Server
	// Now is the clock presigned addresses expire by.
	Now func() time.Time
	// BeforeCopy, when set, runs at the start of each Copy: a test puts a
	// file again there, between the check and the copy.
	BeforeCopy func(from Bucket, fromKey string)
	// BeforeDelete, when set, runs at the start of each Delete.
	BeforeDelete func(b Bucket, key string)
}

type memObj struct {
	body  []byte
	mime  string
	cache string
	at    time.Time
}

// etag is what S3 answers for an object put in one go: the MD5 of its bytes.
func (o memObj) etag() string {
	sum := md5.Sum(o.body)
	return hex.EncodeToString(sum[:])
}

func NewMem() *Mem {
	m := &Mem{objs: map[string]memObj{}, Now: time.Now}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	return m
}

func (m *Mem) Close() { m.srv.Close() }

func id(b Bucket, key string) string { return string(b) + "/" + key }

func (m *Mem) serve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	key := strings.TrimPrefix(r.URL.Path, "/")
	exp, _ := strconv.ParseInt(q.Get("exp"), 10, 64)
	if q.Get("m") != r.Method || m.Now().Unix() > exp {
		http.Error(w, "AccessDenied", http.StatusForbidden)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if r.Header.Get("Content-Type") != q.Get("type") || strconv.FormatInt(r.ContentLength, 10) != q.Get("size") {
			http.Error(w, "SignatureDoesNotMatch", http.StatusForbidden)
			return
		}
		body := make([]byte, r.ContentLength)
		if _, err := readFull(r, body); err != nil {
			http.Error(w, "IncompleteBody", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.objs[key] = memObj{body: body, mime: q.Get("type"), at: m.Now()}
		m.mu.Unlock()
	case http.MethodGet:
		m.mu.Lock()
		o, ok := m.objs[key]
		m.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", o.mime)
		_, _ = w.Write(o.body)
	}
}

func readFull(r *http.Request, p []byte) (int, error) {
	n := 0
	for n < len(p) {
		k, err := r.Body.Read(p[n:])
		n += k
		if err != nil {
			if n == len(p) {
				return n, nil
			}
			return n, err
		}
	}
	return n, nil
}

func (m *Mem) PresignPut(_ context.Context, b Bucket, key, mime string, size int64, ttl time.Duration) (string, map[string]string, error) {
	u := m.srv.URL + "/" + id(b, key) + "?m=PUT&type=" + mime + "&size=" + strconv.FormatInt(size, 10) +
		"&exp=" + strconv.FormatInt(m.Now().Add(ttl).Unix(), 10)
	return u, map[string]string{"Content-Type": mime}, nil
}

func (m *Mem) PresignGet(_ context.Context, b Bucket, key string, ttl time.Duration) (string, error) {
	return m.srv.URL + "/" + id(b, key) + "?m=GET&exp=" + strconv.FormatInt(m.Now().Add(ttl).Unix(), 10), nil
}

func (m *Mem) Head(_ context.Context, b Bucket, key string) (Info, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objs[id(b, key)]
	if !ok {
		return Info{}, ErrNotFound
	}
	return Info{Size: int64(len(o.body)), ContentType: o.mime, Modified: o.at, ETag: o.etag()}, nil
}

func (m *Mem) Get(_ context.Context, b Bucket, key string, max int64, match string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objs[id(b, key)]
	if !ok {
		return nil, ErrNotFound
	}
	if match != "" && o.etag() != match {
		return nil, ErrChanged
	}
	body := o.body
	if max > 0 && int64(len(body)) > max {
		body = body[:max]
	}
	return append([]byte(nil), body...), nil
}

func (m *Mem) GetRange(_ context.Context, b Bucket, key string, off, n int64) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objs[id(b, key)]
	if !ok {
		return nil, ErrNotFound
	}
	if off < 0 || off > int64(len(o.body)) {
		return []byte{}, nil
	}
	end := min(off+max(n, 0), int64(len(o.body)))
	return append([]byte(nil), o.body[off:end]...), nil
}

func (m *Mem) Put(_ context.Context, b Bucket, key, mime, cacheControl string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objs[id(b, key)] = memObj{body: append([]byte(nil), body...), mime: mime, cache: cacheControl, at: m.Now()}
	return nil
}

func (m *Mem) Open(ctx context.Context, b Bucket, key string) (io.ReadCloser, error) {
	body, err := m.Get(ctx, b, key, 0, "")
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}

func (m *Mem) PutReader(ctx context.Context, b Bucket, key, mime, cacheControl string, body io.Reader, size int64) error {
	data, err := io.ReadAll(io.LimitReader(body, size+1))
	if err != nil {
		return err
	}
	if int64(len(data)) != size {
		return fmt.Errorf("storage: %d bytes said, %d sent", size, len(data))
	}
	return m.Put(ctx, b, key, mime, cacheControl, data)
}

func (m *Mem) Copy(_ context.Context, from Bucket, fromKey string, to Bucket, toKey, mime, cacheControl, match string) error {
	if m.BeforeCopy != nil {
		m.BeforeCopy(from, fromKey)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objs[id(from, fromKey)]
	if !ok {
		return ErrNotFound
	}
	if match != "" && o.etag() != match {
		return ErrChanged
	}
	o.mime, o.cache, o.at = mime, cacheControl, m.Now()
	m.objs[id(to, toKey)] = o
	return nil
}

func (m *Mem) Delete(_ context.Context, b Bucket, key string) error {
	if m.BeforeDelete != nil {
		m.BeforeDelete(b, key)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objs, id(b, key))
	return nil
}

func (m *Mem) List(_ context.Context, b Bucket, prefix string, fn func(Object) bool) error {
	m.mu.Lock()
	var out []Object
	for k, o := range m.objs {
		if key, ok := strings.CutPrefix(k, string(b)+"/"); ok && strings.HasPrefix(key, prefix) {
			out = append(out, Object{Key: key, Size: int64(len(o.body)), Modified: o.at})
		}
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	for _, o := range out {
		if !fn(o) {
			break
		}
	}
	return nil
}

func (m *Mem) PublicURL(key string) string { return "https://cdn.test/" + key }

// Has reports whether an object is there.
func (m *Mem) Has(b Bucket, key string) bool {
	_, err := m.Head(context.Background(), b, key)
	return err == nil
}

// Len counts the objects of a bucket.
func (m *Mem) Len(b Bucket) int {
	n := 0
	_ = m.List(context.Background(), b, "", func(Object) bool { n++; return true })
	return n
}
