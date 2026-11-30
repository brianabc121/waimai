package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// sseEvent is one event read off a live stream.
type sseEvent struct {
	name string
	data map[string]any
}

// stream opens a live stream as the client and passes on its events.
func stream(t *testing.T, c *client, path string) chan sseEvent {
	t.Helper()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path, nil)
	req.Header.Set("X-Forwarded-For", c.ip)
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("open %s: %v %v", path, err, resp)
	}
	t.Cleanup(func() { resp.Body.Close() })
	ch := make(chan sseEvent, 32)
	go func() {
		buf, rest := make([]byte, 4096), ""
		for {
			n, err := resp.Body.Read(buf)
			rest += string(buf[:n])
			for {
				i := strings.Index(rest, "\n\n")
				if i < 0 {
					break
				}
				var ev sseEvent
				for _, line := range strings.Split(rest[:i], "\n") {
					switch {
					case strings.HasPrefix(line, "event: "):
						ev.name = strings.TrimPrefix(line, "event: ")
					case strings.HasPrefix(line, "data: "):
						_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev.data)
					}
				}
				rest = rest[i+2:]
				if ev.name != "" {
					ch <- ev
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case ev := <-ch:
		if ev.name != "ready" {
			t.Fatalf("%s opened with %v", path, ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("%s did not open", path)
	}
	return ch
}

// typed waits for the next "正在输入…" on the stream; nil when none comes.
func typed(ch chan sseEvent, d time.Duration) map[string]any {
	deadline := time.After(d)
	for {
		select {
		case ev := <-ch:
			if ev.name == "typing" {
				return ev.data
			}
		case <-deadline:
			return nil
		}
	}
}

// TestTypingOverHTTP: "正在输入…" goes to the other side of the
// conversation only, names no member of the staff, and is not said again
// within a moment (docs/IM_UX_DESIGN.md §6.14).
func TestTypingOverHTTP(t *testing.T) {
	f, f2 := newFixture(t), newFixture(t)
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, owner2, kitchen := login(t, f.owner), login(t, f2.owner), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	custID := id(cust)
	var thread int64
	if err := a.DB.QueryRow(context.Background(), `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`,
		custID, f.branchID).Scan(&thread); err != nil {
		t.Fatal(err)
	}

	desk := stream(t, owner, "/merchant/branches/"+bid+"/events")
	desk2 := stream(t, owner2, fmt.Sprintf("/merchant/branches/%d/events", f2.branchID))
	me := stream(t, cust, "/customer/events")
	otherMe := stream(t, other, "/customer/events")
	platform := stream(t, admin, "/admin/support/events")
	time.Sleep(300 * time.Millisecond) // let the listener settle

	// the customer writes to the store: the store's desk knows them by their id
	cust.want(200, "", "POST", "/customer/typing", map[string]any{"kind": "store", "id": thread})
	if got := typed(desk, 3*time.Second); got == nil || got["k"] != "store" || got["w"] != "customer" || got["id"].(float64) != float64(custID) {
		t.Fatalf("store desk heard %v", got)
	}
	if got := typed(desk2, 500*time.Millisecond); got != nil {
		t.Fatalf("another store heard %v", got)
	}
	// said again at once: nothing new goes out
	cust.want(200, "", "POST", "/customer/typing", map[string]any{"kind": "store", "id": thread})
	if got := typed(desk, 500*time.Millisecond); got != nil {
		t.Fatalf("a second hint at once: %v", got)
	}
	// from the store's page, before or after the first message: the same
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/typing", nil)
	if got := typed(desk, 3*time.Second); got == nil || got["w"] != "customer" || got["id"].(float64) != float64(custID) {
		t.Fatalf("store desk heard %v", got)
	}
	other.want(404, "NOT_FOUND", "POST", "/customer/chats/no-such-store-"+bid+"/typing", nil)
	// someone else's conversation, or one that has no typing
	other.want(404, "NOT_FOUND", "POST", "/customer/typing", map[string]any{"kind": "store", "id": thread})
	cust.want(422, "VALIDATION", "POST", "/customer/typing", map[string]any{"kind": "group", "id": 1})

	// the store answers: the customer hears "store", with the thread they know
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/typing", bid, custID), nil)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/chats/%d/typing", bid, custID), nil)
	got := typed(me, 3*time.Second)
	if got == nil || got["k"] != "store" || got["w"] != "store" || got["id"].(float64) != float64(thread) {
		t.Fatalf("customer heard %v", got)
	}
	for k := range got {
		if k != "k" && k != "id" && k != "w" {
			t.Fatalf("the hint says more than it should: %v", got)
		}
	}
	if got := typed(otherMe, 500*time.Millisecond); got != nil {
		t.Fatalf("another customer heard %v", got)
	}

	// support: the platform hears the customer, the customer hears the platform
	cust.want(200, "", "POST", "/customer/typing", map[string]any{"kind": "support", "id": 0})
	if got := typed(platform, 3*time.Second); got == nil || got["k"] != "support" || got["p"] != fmt.Sprintf("c_%d", custID) || got["w"] != "customer" {
		t.Fatalf("platform heard %v", got)
	}
	if got := typed(desk, 500*time.Millisecond); got != nil {
		t.Fatalf("the store heard the customer write to the platform: %v", got)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/support/c_%d/typing", custID), nil)
	if got := typed(me, 3*time.Second); got == nil || got["k"] != "support" || got["w"] != "platform" {
		t.Fatalf("customer heard %v", got)
	}
	// a store writes to the platform
	owner.want(200, "", "POST", "/merchant/branches/"+bid+"/support/typing", nil)
	if got := typed(platform, 3*time.Second); got == nil || got["p"] != "s_"+bid || got["w"] != "store" {
		t.Fatalf("platform heard %v", got)
	}
	admin.want(200, "", "POST", "/admin/support/s_"+bid+"/typing", nil)
	if got := typed(desk, 3*time.Second); got == nil || got["k"] != "support" || got["w"] != "platform" {
		t.Fatalf("store heard %v", got)
	}
	// only administrators hear the support desk
	st, _ := owner.do("GET", "/admin/support/events", nil)
	if st == 200 {
		t.Fatal("a store opened the platform's stream")
	}
}
