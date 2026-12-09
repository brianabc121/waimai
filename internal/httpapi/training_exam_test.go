package httpapi_test

import (
	"fmt"
	"testing"
)

// The question bank and practice over HTTP (docs/TRAINING_EXAM_DESIGN.md
// §13.2): the owner writes a question in the bank, the order taker may not;
// staff practise it and send their answers; the wrong book's setting.
func TestTrainingBankOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d/training", f.branchID)

	q := map[string]any{"chapter": 0, "kind": "yesno", "text": "上班先洗手", "answer": []int{0}, "explain": "洗手 20 秒"}
	desk.want(403, "FORBIDDEN", "POST", base+"/bank", q)
	desk.want(403, "FORBIDDEN", "GET", base+"/bank", nil)
	owner.want(422, "TRAINING_QUESTION_INCOMPLETE", "POST", base+"/bank", map[string]any{"chapter": 0, "kind": "one", "text": "选哪个",
		"options": []string{"A", "B"}})
	b := owner.want(200, "", "POST", base+"/bank", q)
	key := b["key"].(string)
	bank := owner.want(200, "", "GET", base+"/bank", nil)
	if len(bank["questions"].([]any)) != 1 || bank["wrong_clear"] != 2.0 {
		t.Fatalf("the bank: %v", bank)
	}
	owner.want(200, "", "PUT", fmt.Sprintf("%s/bank/%v", base, b["id"]), map[string]any{"chapter": 0, "kind": "yesno", "text": "上班先洗手",
		"answer": []int{0}})

	// the order taker practises it: wrong, in the wrong book
	p := desk.want(200, "", "GET", "/work/practice?lang=zh", nil)
	if qs := p["questions"].([]any); len(qs) != 1 || qs[0].(map[string]any)["key"] != key {
		t.Fatalf("practice: %v", p)
	}
	r := desk.want(200, "", "POST", "/work/practice/answers", map[string]any{"answers": []map[string]any{{"key": key, "picked": []int{1}}}})
	if m := r["mine"].(map[string]any)[key].(map[string]any); m["book"] != true || m["answered"] != 1.0 {
		t.Fatalf("wrong: in the book: %v", r)
	}
	m := desk.want(200, "", "POST", "/work/practice/mark", map[string]any{"key": key, "out": true, "star": true})
	if m["book"] != false || m["star"] != true {
		t.Fatalf("out by hand, starred: %v", m)
	}
	desk.want(404, "NOT_FOUND", "POST", "/work/practice/mark", map[string]any{"key": "b999999999", "star": true})

	// the wrong book's setting: the owner's, 1 to 3
	desk.want(403, "FORBIDDEN", "PUT", base+"/practice-settings", map[string]any{"wrong_clear": 1})
	owner.want(422, "VALIDATION", "PUT", base+"/practice-settings", map[string]any{"wrong_clear": 5})
	owner.want(200, "", "PUT", base+"/practice-settings", map[string]any{"wrong_clear": 1})
	if l := owner.want(200, "", "GET", base, nil); l["wrong_clear"] != 1.0 {
		t.Fatalf("the library says 1: %v", l["wrong_clear"])
	}

	owner.want(200, "", "DELETE", fmt.Sprintf("%s/bank/%v", base, b["id"]), nil)
	if p := desk.want(200, "", "GET", "/work/practice", nil); len(p["questions"].([]any)) != 0 {
		t.Fatalf("deleted, not practised: %v", p)
	}
}
