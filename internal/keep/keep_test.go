package keep

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestGet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		s := New[int](time.Minute, 100)
		reads := 0
		get := func(key string, fresh bool) (int, time.Time) {
			t.Helper()
			f := s.Get
			if fresh {
				f = s.Fresh
			}
			v, at, err := f(ctx, key, func(context.Context) (int, error) { reads++; return reads, nil })
			if err != nil {
				t.Fatal(err)
			}
			return v, at
		}
		began := time.Now()
		if v, at := get("a", false); v != 1 || !at.Equal(began) {
			t.Fatalf("first: %d of %s", v, at)
		}
		time.Sleep(59 * time.Second)
		if v, at := get("a", false); v != 1 || !at.Equal(began) {
			t.Fatalf("from memory: %d of %s", v, at)
		}
		if v, _ := get("b", false); v != 2 {
			t.Fatalf("another key: %d", v)
		}
		time.Sleep(time.Second)
		if v, at := get("a", false); v != 3 || !at.Equal(began.Add(time.Minute)) {
			t.Fatalf("a minute old: %d of %s", v, at)
		}
		// somebody asks for a new one, and the others get that
		if v, _ := get("a", true); v != 4 {
			t.Fatalf("asked for afresh: %d", v)
		}
		if v, _ := get("a", false); v != 4 {
			t.Fatalf("after it: %d", v)
		}
		// something changed that b was worked out from
		s.Forget(func(k string) bool { return k == "b" })
		if v, _ := get("a", false); v != 4 {
			t.Fatalf("a was not about it: %d", v)
		}
		if v, _ := get("b", false); v != 5 {
			t.Fatalf("b was: %d", v)
		}
		s.Forget(nil)
		if v, _ := get("a", false); v != 6 {
			t.Fatalf("all forgotten: %d", v)
		}
	})
}

// Those who ask together wait for one working out, which goes on when the
// one who began it leaves; one who asks after a change gets their own.
func TestTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New[int](time.Minute, 100)
		var reads atomic.Int32
		read := func(ctx context.Context) (int, error) {
			n := reads.Add(1)
			select {
			case <-time.After(5 * time.Second):
				return int(n), nil
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
		first, leave := context.WithCancel(context.Background())
		var all sync.WaitGroup
		all.Go(func() {
			if _, _, err := s.Get(first, "k", read); !errors.Is(err, context.Canceled) {
				t.Errorf("who left: %v", err)
			}
		})
		synctest.Wait()
		for range 5 {
			all.Go(func() {
				if v, _, err := s.Get(context.Background(), "k", read); v != 1 || err != nil {
					t.Errorf("who waited: %d %v", v, err)
				}
			})
		}
		synctest.Wait()
		leave()
		time.Sleep(time.Second)
		s.Forget(func(k string) bool { return k == "k" }) // a change it is about
		all.Go(func() {
			if v, _, err := s.Get(context.Background(), "k", read); v != 2 || err != nil {
				t.Errorf("after the change: %d %v", v, err)
			}
		})
		all.Wait()
		// the one from before the change was not kept
		if v, _, _ := s.Peek("k"); v != 2 || reads.Load() != 2 {
			t.Fatalf("kept %d after %d readings", v, reads.Load())
		}
	})
}

// Review bea0966 B58-12: full, the oldest go to make room, not everything.
func TestFullDropsTheOldest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New[int](time.Hour, 50)
		put := func(i int) {
			t.Helper()
			if _, _, err := s.Get(context.Background(), fmt.Sprint(i), func(context.Context) (int, error) { return i, nil }); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
		}
		for i := range 50 {
			put(i)
		}
		put(50)
		for i := range 51 {
			if _, _, there := s.Peek(fmt.Sprint(i)); there != (i >= 5) {
				t.Fatalf("%d is kept: %v", i, there)
			}
		}
		for i := 51; i < 300; i++ {
			put(i)
			if len(s.m) > 50 || len(s.m) < 45 {
				t.Fatalf("%d kept after %d", len(s.m), i)
			}
		}
	})
}

func TestNotKept(t *testing.T) {
	ctx := context.Background()
	s := New[int](time.Minute, 3)
	bad := errors.New("down")
	if _, _, err := s.Get(ctx, "a", func(context.Context) (int, error) { return 0, bad }); !errors.Is(err, bad) {
		t.Fatal(err)
	}
	if _, _, ok := s.Peek("a"); ok {
		t.Fatal("an error was kept")
	}
	if _, _, err := s.Get(ctx, "a", func(context.Context) (int, error) { panic("oops") }); err == nil {
		t.Fatal("a panic is no answer")
	}
	// never more than it may hold
	for i := range 10 {
		if _, _, err := s.Get(ctx, fmt.Sprint(i), func(context.Context) (int, error) { return i, nil }); err != nil {
			t.Fatal(err)
		}
		if len(s.m) > 3 {
			t.Fatalf("%d kept", len(s.m))
		}
	}
	// off
	off, n := New[int](0, 3), 0
	for range 3 {
		if v, _, err := off.Get(ctx, "a", func(context.Context) (int, error) { n++; return n, nil }); v != n || err != nil {
			t.Fatalf("%d of %d: %v", v, n, err)
		}
	}
	if n != 3 {
		t.Fatalf("%d readings with nothing kept", n)
	}
}

// Review bea0966 B58-4: a change that is not about an answer being worked out
// leaves it to be kept, and those who ask meanwhile wait for the one.
func TestForgetsOnlyWhatChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New[int](time.Minute, 100)
		var reads atomic.Int32
		read := func(context.Context) (int, error) {
			n := reads.Add(1)
			time.Sleep(time.Second)
			return int(n), nil
		}
		var all sync.WaitGroup
		for range 5 {
			all.Go(func() {
				if v, _, err := s.Get(context.Background(), "k", read); v != 1 || err != nil {
					t.Errorf("%d %v", v, err)
				}
			})
			time.Sleep(200 * time.Millisecond)
			s.Forget(func(k string) bool { return k == "other" })
		}
		all.Wait()
		if v, _, there := s.Peek("k"); !there || v != 1 || reads.Load() != 1 || len(s.now) != 0 {
			t.Fatalf("kept %d (%v) after %d readings, %d under way", v, there, reads.Load(), len(s.now))
		}
		// about it: worked out again, and only the later one is kept
		s.Forget(nil)
		all.Go(func() { _, _, _ = s.Get(context.Background(), "k", read) })
		time.Sleep(500 * time.Millisecond)
		s.Forget(func(k string) bool { return k == "k" })
		if v, _, _ := s.Get(context.Background(), "k", read); v != 3 {
			t.Fatalf("after the change: %d", v)
		}
		all.Wait()
		if v, _, _ := s.Peek("k"); v != 3 || len(s.now) != 0 {
			t.Fatalf("kept %d, %d under way", v, len(s.now))
		}
	})
}
