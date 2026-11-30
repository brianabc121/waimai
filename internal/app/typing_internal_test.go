package app

import "testing"

// TestTypingSent: a message starts the writer's count again, so the next
// "正在输入…" is heard at once, even within a second; only the writer's own
// counts start again, not another customer's whose number begins the same.
func TestTypingSent(t *testing.T) {
	keys := []string{"c905s" + "makati", "c905store12", "c905support0", "c9051smakati", "b907c905", "b907c906", "s907", "pc_905"}
	for _, k := range keys {
		typingDone(k)
		if typingSoon(k) {
			t.Fatalf("%s: new, so not soon", k)
		}
	}
	soon := func(k string) bool { return typingSoon(k) }
	typingSent("c_905", "b_907")
	for _, k := range []string{"c905smakati", "c905store12", "c905support0"} {
		if soon(k) {
			t.Errorf("%s: the customer sent a message, the next typing must go through", k)
		}
	}
	if !soon("c9051smakati") {
		t.Error("another customer (9051) must keep their count")
	}
	typingSent("b_907", "c_905")
	if soon("b907c905") {
		t.Error("the store wrote to customer 905: its next typing goes through")
	}
	if !soon("b907c906") {
		t.Error("the store's typing to another customer keeps its count")
	}
	typingSent("s_907", "p_1")
	if soon("s907") {
		t.Error("the store wrote to the platform: its next typing goes through")
	}
	typingSent("p_1", "c_905")
	if soon("pc_905") {
		t.Error("the platform wrote to the customer: its next typing goes through")
	}
}
