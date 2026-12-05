package httpapi

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// answerCache keeps public answers that read many rows for a short while,
// as long as the public pages (PAGE_CACHE_SECONDS; 0 keeps nothing, as in
// the tests): the same question asked again reads nothing
// (docs/SECURITY_REVIEW_NEW_MODULES.md R18).
type answerCache struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[string]cachedAnswer
}

type cachedAnswer struct {
	v  any
	at time.Time
}

// answerCacheMax is how many answers are kept; past it the cache starts over.
const answerCacheMax = 2000

func newAnswerCache(seconds string) *answerCache {
	n, err := strconv.Atoi(strings.TrimSpace(seconds))
	if err != nil || n < 0 {
		n = 0
	}
	return &answerCache{ttl: time.Duration(n) * time.Second, m: map[string]cachedAnswer{}}
}

func (ac *answerCache) get(key string) (any, bool) {
	if ac == nil || ac.ttl == 0 {
		return nil, false
	}
	ac.mu.Lock()
	defer ac.mu.Unlock()
	x, ok := ac.m[key]
	if !ok || time.Since(x.at) >= ac.ttl {
		return nil, false
	}
	return x.v, true
}

func (ac *answerCache) put(key string, v any) {
	if ac == nil || ac.ttl == 0 {
		return
	}
	ac.mu.Lock()
	defer ac.mu.Unlock()
	if len(ac.m) >= answerCacheMax {
		ac.m = map[string]cachedAnswer{}
	}
	ac.m[key] = cachedAnswer{v: v, at: time.Now()}
}
