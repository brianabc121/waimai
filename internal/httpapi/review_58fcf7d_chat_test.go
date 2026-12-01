package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// review 58fcf7d M19: the platform's support answers many customers; the
// hourly cap of voice messages is for each conversation, not for all of them.
func TestReviewSupportVoiceCapPerConversation(t *testing.T) {
	newFixture(t)
	a.IM = nil
	cust, admin := verifiedCustomer(t), adminClient(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM := fmt.Sprintf("c_%d", custID)
	voice := recording(t, "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:a", "libopus", "voice.webm")
	keepIntegrations(t)
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": "own"}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": ""}})
	})
	cust.want(200, "", "POST", "/customer/im/p_1/messages", map[string]any{"text": "在吗", "client_id": "v0"})
	ctx := context.Background()
	fill := func(peer string) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content)
			SELECT md5(random()::text || n), 'p_1', $1, 'voice', 'audio/mp4', 1, 1, '\x00'::bytea FROM generate_series(1, 30) n`, peer); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM chat_media WHERE owner='p_1' AND size=1`) })
	// thirty to other customers this hour: this one is still answered
	fill("c_99999999")
	if st, out := raw(t, admin, "/admin/support/"+cIM+"/voice", voice); st != 200 {
		t.Fatalf("support's voice to another customer: %d %v", st, out)
	}
	// thirty to this customer: the cap holds
	fill(cIM)
	if st, out := raw(t, admin, "/admin/support/"+cIM+"/voice", voice); st != 429 || fmt.Sprint(out["error"]) == "" ||
		out["error"].(map[string]any)["code"] != "CHAT_TOO_FAST" {
		t.Fatalf("over the cap in one conversation: %d %v", st, out)
	}
}

// review 58fcf7d M21: a message sent again (offline, or the answer was lost)
// that the server kept already went out, even if a check would refuse a new one now.
func TestReviewResentMessageIsSent(t *testing.T) {
	f := newFixture(t)
	a.IM = nil
	cust, admin := verifiedCustomer(t), adminClient(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	bid := fmt.Sprint(f.branchID)
	keepIntegrations(t)
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": "own"}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": ""}})
	})
	mine := "/customer/im/b_" + bid + "/messages"
	first := cust.want(200, "", "POST", mine, map[string]any{"text": "要两份", "client_id": "r1"})
	// the store blocks the customer: a new message is refused
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `INSERT INTO chat_blocks (customer_id, branch_id) VALUES ($1,$2)`, custID, f.branchID); err != nil {
		t.Fatal(err)
	}
	if st, out := cust.do("POST", mine, map[string]any{"text": "还在吗", "client_id": "r2"}); st == 200 {
		t.Fatalf("a new message from a blocked customer: %v", out)
	}
	// the one kept before, sent again, went out
	again := cust.want(200, "", "POST", mine, map[string]any{"text": "要两份", "client_id": "r1"})
	if again["clientMsgID"] != first["clientMsgID"] {
		t.Fatalf("sent again: %v, first %v", again, first)
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.customer_id=$1 AND t.branch_id=$2 AND m.client_msg_id='r1'`, custID, f.branchID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("kept %d times", n)
	}
}
