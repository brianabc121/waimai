package app

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// userKeep is how long who is signed in, and what they may do, may be
// answered from memory when they only look at something
// (docs/PERFORMANCE_DESIGN.md P8, Q2). Finding it out takes eight queries,
// and a page asks for a dozen things at once.
//
// Whatever changes something reads it afresh, always. And nothing old is
// served after a change made here: a write by someone of a store makes this
// process forget everybody of that merchant (StaffWriting), and what other
// processes changed about somebody's sign-in or permissions is told by
// Event.Reauth, Event.ReauthAll and Event.SignedOut (HeardUsers). What is
// left is a change whose hint got lost: that person can look for ten seconds
// more, and do nothing.
const userKeep = 10 * time.Second

type userCache struct {
	mu sync.Mutex
	m  map[string]keptUser // by the session's token hash
	// gen counts the beginnings and ends of writes and the forgettings: one
	// who asks after one of them does not join a reading from before it.
	gen uint64
	// reads are the readings under way, each with what was forgotten since it
	// began: what it read is not kept when that was about them. It is known
	// only then whose sign-in it is; and with every write anywhere keeping
	// all of them out, a busy hour kept none (review bea0966 B58-4).
	reads map[*userRead]bool
	// writing: requests changing something now, by merchant and (negative)
	// by person; all: those of the platform's administrators, who may change
	// anybody.
	writing map[int64]int
	all     int
	reading singleflight.Group
}

type userRead struct{ changes []whichUsers }

// whichUsers picks people out of those kept, by the session's token hash too.
type whichUsers func(key string, k keptUser) bool

type keptUser struct {
	at time.Time
	u  *User
}

// UserToRead is UserBySession for a request that only reads.
func (a *App) UserToRead(ctx context.Context, token string) (*User, error) {
	c, key := a.users, string(hashToken(token))
	c.mu.Lock()
	k, ok := c.m[key]
	if ok && time.Since(k.at) < userKeep && !c.changing(k.u) {
		c.mu.Unlock()
		return k.u.copy(), nil
	}
	gen := c.gen
	c.mu.Unlock()
	// The requests of one page come together and wait for one reading. One
	// that comes after a change does not join a reading from before it.
	ch := c.reading.DoChan(key+strconv.FormatUint(gen, 10), func() (_ any, err error) {
		// as in keep.Fresh: it runs apart from the request, where nothing else
		// catches a panic (the whole process went down with it), and with
		// nothing of the request, whose context gin uses again once it
		// answered (review bea0966 B58-6, B58-7)
		defer func() {
			if p := recover(); p != nil {
				log.Printf("read a sign-in: panic: %v\n%s", p, debug.Stack())
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r := &userRead{}
		c.mu.Lock()
		if c.reads == nil {
			c.reads = map[*userRead]bool{}
		}
		c.reads[r] = true
		c.mu.Unlock()
		at := time.Now()
		var u *User
		defer func() { c.done(r, key, keptUser{at, u}) }()
		if u, err = a.UserBySession(ctx, token); err != nil {
			u = nil
			return nil, err
		}
		return u, nil
	})
	select {
	case r := <-ch:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.(*User).copy(), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// copy is the user for one request: the lists of roles are its own.
func (u *User) copy() *User {
	x := *u
	x.Roles, x.HQ = slices.Clone(u.Roles), slices.Clone(u.HQ)
	return &x
}

// done ends a reading, and keeps what it read (k.u, nil: nobody) unless that
// was forgotten meanwhile.
func (c *userCache) done(r *userRead, key string, k keptUser) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.reads, r)
	if k.u == nil || slices.ContainsFunc(r.changes, func(which whichUsers) bool { return which(key, k) }) {
		return
	}
	if c.m == nil {
		c.m = map[string]keptUser{}
	}
	if len(c.m) >= 1000 {
		c.drop(func(_ string, k keptUser) bool { return time.Since(k.at) >= userKeep })
	}
	c.m[key] = k
}

func (c *userCache) drop(which whichUsers) {
	for key, k := range c.m {
		if which(key, k) {
			delete(c.m, key)
		}
	}
}

// changed notes a write that began or ended, or people to forget, and drops
// those it is about, also from what is being read now. The lock is held.
func (c *userCache) changed(which whichUsers) {
	c.gen++
	for r := range c.reads {
		r.changes = append(r.changes, which)
	}
	c.drop(which)
}

// circle is whom a change by u may be about: themselves and the merchants
// they work for.
func circle(u *User) []int64 {
	out := []int64{-u.ID}
	for _, r := range u.Roles {
		if !slices.Contains(out, r.MerchantID) {
			out = append(out, r.MerchantID)
		}
	}
	for _, h := range u.HQ {
		if !slices.Contains(out, h.MerchantID) {
			out = append(out, h.MerchantID)
		}
	}
	return out
}

// changing says whether a request at work now may change what is known of u.
func (c *userCache) changing(u *User) bool {
	return c.all > 0 || slices.ContainsFunc(circle(u), func(id int64) bool { return c.writing[id] > 0 })
}

// StaffWriting says that a request by u that changes something begins; the
// function it returns, that it ended. Between the two nobody it may be about
// is answered from memory, and afterwards nothing older is.
func (a *App) StaffWriting(u *User) (done func()) {
	c, ids := a.users, circle(u)
	c.count(ids, u.IsPlatformAdmin, 1)
	return func() { c.count(ids, u.IsPlatformAdmin, -1) }
}

func (c *userCache) count(ids []int64, all bool, by int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writing == nil {
		c.writing = map[int64]int{}
	}
	for _, id := range ids {
		if c.writing[id] += by; c.writing[id] <= 0 {
			delete(c.writing, id)
		}
	}
	if all {
		c.all += by
	}
	if by > 0 {
		// begun: they are read afresh till it ends (changing), and forgotten then
		c.gen++
		return
	}
	c.changed(func(_ string, k keptUser) bool {
		return all || slices.ContainsFunc(circle(k.u), func(id int64) bool { return slices.Contains(ids, id) })
	})
}

// HeardUsers forgets the people an event is about; missed: events may have
// been missed, so everybody.
func (a *App) HeardUsers(ev Event, missed bool) {
	if !missed && !ev.ReauthAll && len(ev.Reauth) == 0 && len(ev.SignedOut) == 0 {
		return
	}
	c := a.users
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changed(func(_ string, k keptUser) bool {
		return missed || slices.Contains(ev.Reauth, k.u.ID) || slices.Contains(ev.SignedOut, k.u.ID) ||
			// head office people have the store's permissions too
			ev.ReauthAll && (len(k.u.HQ) > 0 || slices.ContainsFunc(k.u.Roles, func(r BranchRole) bool { return r.BranchID == ev.BranchID }))
	})
}

// forgetSession forgets one sign-in, which just ended.
func (a *App) forgetSession(token string) {
	c := a.users
	c.mu.Lock()
	defer c.mu.Unlock()
	ended := string(hashToken(token))
	c.changed(func(key string, _ keptUser) bool { return key == ended })
}

// signedOut tells every process that these people's sign-ins ended.
func signedOut(ctx context.Context, q Querier, userIDs ...int64) error {
	return notify(ctx, q, Event{SignedOut: userIDs})
}
