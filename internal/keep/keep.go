// Package keep keeps answers that take long to work out in memory for a
// while (docs/RECOMPUTE_DESIGN.md CF14). It is the one place for that, so
// that everything kept follows the same three rules: requests that ask the
// same together wait for one working out; an answer is dropped when it is too
// old; and once something changed, nothing from before is given out.
//
// Not for prices, stock, sold out, opening hours, balances, an order's state,
// whether a coupon works, or a store's own takings: those are read each time.
// Who is signed in is kept by internal/app/user_cache.go, which has rules of
// its own about writes under way.
package keep

import (
	"context"
	"fmt"
	"log"
	"maps"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// readTime is the longest one working out may take: it goes on when the
// request that began it is gone, for the others that wait.
const readTime = 30 * time.Second

// Store keeps answers of one kind, by key. What it gives out is shared:
// nobody may change it.
type Store[T any] struct {
	keep time.Duration
	max  int
	mu   sync.Mutex
	m    map[string]kept[T]
	// now are the answers being worked out, by key. One is taken out as it is
	// done, or when what it is worked out from changed: then it is not kept,
	// and who asks after that has a new one worked out. Only those a change is
	// about: with every write anywhere keeping all of them out, a busy hour
	// kept none (review bea0966 B58-4).
	now     map[string]uint64
	begun   uint64 // how many were
	reading singleflight.Group
}

type kept[T any] struct {
	v  T
	at time.Time
}

// New keeps up to most answers, each for a time; 0 keeps none, and every
// request works its answer out.
func New[T any](keep time.Duration, most int) *Store[T] {
	return &Store[T]{keep: keep, max: most, m: map[string]kept[T]{}, now: map[string]uint64{}}
}

// Peek answers from memory only.
func (s *Store[T]) Peek(key string) (T, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.m[key]
	if !ok || time.Since(k.at) >= s.keep {
		var none T
		return none, time.Time{}, false
	}
	return k.v, k.at, true
}

// Get answers from memory, or works the answer out and keeps it. The time is
// when the working out began. read is given a context of its own, and must not
// use the request's.
func (s *Store[T]) Get(ctx context.Context, key string, read func(context.Context) (T, error)) (T, time.Time, error) {
	if v, at, ok := s.Peek(key); ok {
		return v, at, nil
	}
	return s.Fresh(ctx, key, read)
}

// Fresh works the answer out now, for somebody who asked for that, and keeps
// it for the others.
func (s *Store[T]) Fresh(ctx context.Context, key string, work func(context.Context) (T, error)) (T, time.Time, error) {
	if s.keep <= 0 {
		at := time.Now()
		v, err := work(ctx)
		return v, at, err
	}
	// joined under the lock: what is in now is still at work, and its done
	// waits for the lock
	s.mu.Lock()
	n, at := s.now[key]
	if !at {
		s.begun++
		n = s.begun
		s.now[key] = n
	}
	ch := s.reading.DoChan(strconv.FormatUint(n, 10)+" "+key, func() (_ any, err error) {
		k, read := kept[T]{at: time.Now()}, false
		defer func() { s.done(key, n, k, read) }()
		// it runs apart from the request, where nothing else catches a panic
		defer func() {
			if p := recover(); p != nil {
				log.Printf("keep %q: panic: %v\n%s", key, p, debug.Stack())
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		// nothing of the request: gin uses its context again once it answered
		ctx, cancel := context.WithTimeout(context.Background(), readTime)
		defer cancel()
		if k.v, err = work(ctx); err != nil {
			return nil, err
		}
		read = true
		return k, nil
	})
	s.mu.Unlock()
	var none T
	select {
	case r := <-ch:
		if r.Err != nil {
			return none, time.Time{}, r.Err
		}
		k := r.Val.(kept[T])
		return k.v, k.at, nil
	case <-ctx.Done():
		return none, time.Time{}, ctx.Err()
	}
}

// done ends the working out numbered n, and keeps what it read unless that
// was forgotten meanwhile.
func (s *Store[T]) done(key string, n uint64, k kept[T], read bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now[key] != n {
		return
	}
	delete(s.now, key)
	if !read {
		return
	}
	if _, there := s.m[key]; !there && len(s.m) >= s.max {
		for key, old := range s.m {
			if time.Since(old.at) >= s.keep {
				delete(s.m, key)
			}
		}
		if len(s.m) >= s.max {
			s.dropOldest()
		}
	}
	s.m[key] = k
}

// dropOldest makes room by a tenth: everything went, and with addresses made
// up of what people type and crawlers ask, one more emptied it for all
// (review bea0966 B58-12). The lock is held.
func (s *Store[T]) dropOldest() {
	keys := slices.SortedFunc(maps.Keys(s.m), func(a, b string) int { return s.m[a].at.Compare(s.m[b].at) })
	for _, key := range keys[:min(len(keys), len(keys)-s.max+max(1, s.max/10))] {
		delete(s.m, key)
	}
}

// Forget drops the answers whose keys which picks out (nil: all), as
// something they were worked out from changed.
func (s *Store[T]) Forget(which func(key string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.m, func(key string, _ kept[T]) bool { return which == nil || which(key) })
	maps.DeleteFunc(s.now, func(key string, _ uint64) bool { return which == nil || which(key) })
}
