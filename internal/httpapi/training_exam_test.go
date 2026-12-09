package httpapi_test

import (
	"context"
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

// An exam over HTTP (docs/TRAINING_EXAM_DESIGN.md §7, §8): the owner writes
// and publishes it, the order taker fails it with one try, the owner gives
// another, they pass it and have a certificate; the owner reads the scores.
func TestTrainingExamOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d/training", f.branchID)
	var deskID int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&deskID); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"上班先洗手", "围裙每天洗"} {
		owner.want(200, "", "POST", base+"/bank", map[string]any{"chapter": 0, "kind": "yesno", "text": text, "answer": []int{0}})
	}

	in := map[string]any{"title": "上岗考试", "scope": []map[string]any{{"manual": 0, "n": 2}}, "minutes": 10, "pass": 100, "tries": 1,
		"review": "all", "all_branches": true, "rules": []map[string]any{{"target": "all"}}}
	desk.want(403, "FORBIDDEN", "POST", base+"/exams", in)
	e := owner.want(200, "", "POST", base+"/exams", in)
	id := e["id"]
	if e["status"] != "draft" || e["questions"] != 2.0 {
		t.Fatalf("a draft of 2 questions: %v", e)
	}
	if got := owner.want(200, "", "GET", fmt.Sprintf("%s/exams/%v", base, id), nil); got["exam"].(map[string]any)["title"] != "上岗考试" {
		t.Fatalf("the exam: %v", got)
	}
	if mine := desk.want(200, "", "GET", "/work/exams", nil); len(mine["pending"].([]any)) != 0 {
		t.Fatalf("a draft is nobody's to take: %v", mine)
	}
	if p := owner.want(200, "", "POST", fmt.Sprintf("%s/exams/%v/publish", base, id), nil); p["status"] != "live" {
		t.Fatalf("published: %v", p)
	}
	owner.want(409, "EXAM_LIVE", "DELETE", fmt.Sprintf("%s/exams/%v", base, id), nil)
	if l := owner.want(200, "", "GET", base+"/exams", nil); l["live"] != 1.0 || l["waiting"].(float64) < 1 {
		t.Fatalf("the list: %v", l)
	}

	// one try, one wrong: it cannot pass any more and is handed in
	mine := desk.want(200, "", "GET", "/work/exams?lang=zh", nil)
	if p := mine["pending"].([]any); len(p) != 1 || p[0].(map[string]any)["left"] != 1.0 {
		t.Fatalf("one exam, one try: %v", mine)
	}
	v := desk.want(200, "", "POST", fmt.Sprintf("/work/exams/%v/start?lang=zh", id), nil)
	qs := v["questions"].([]any)
	if len(qs) != 2 || qs[0].(map[string]any)["answer"] != nil {
		t.Fatalf("two questions, no answers shown: %v", v)
	}
	first := qs[0].(map[string]any)["key"].(string)
	s := desk.want(200, "", "PUT", fmt.Sprintf("/work/exam-tries/%v/answers", v["id"]), map[string]any{"picked": map[string][]int{first: {1}}})
	if s["hopeless"] != true {
		t.Fatalf("pass 100, one wrong: %v", s)
	}
	done := desk.want(200, "", "POST", fmt.Sprintf("/work/exam-tries/%v/submit?lang=zh", v["id"]), nil)
	if done["passed"] != false || done["score"] != 0.0 || done["left"] != 0.0 {
		t.Fatalf("one wrong, one not answered: %v", done)
	}
	desk.want(409, "EXAM_HANDED_IN", "PUT", fmt.Sprintf("/work/exam-tries/%v/answers", v["id"]), map[string]any{"picked": map[string][]int{}})
	desk.want(409, "EXAM_NO_TRIES", "POST", fmt.Sprintf("/work/exams/%v/start", id), nil)
	right := map[string][]int{}
	for _, q := range done["questions"].([]any) {
		q := q.(map[string]any)
		right[q["key"].(string)] = []int{int(q["answer"].([]any)[0].(float64))}
	}

	// the owner sees it failed, and gives another try
	sc := owner.want(200, "", "GET", base+"/exam-scores", nil)
	if sc["stuck"] != 1.0 {
		t.Fatalf("one stuck: %v", sc)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/exam-scores", nil)
	pp := owner.want(200, "", "GET", fmt.Sprintf("%s/exams/%v/people/%d", base, id, deskID), nil)
	if len(pp["tries"].([]any)) != 1 {
		t.Fatalf("the person's tries: %v", pp)
	}
	if x := owner.want(200, "", "GET", fmt.Sprintf("%s/exam-tries/%v?lang=zh", base, v["id"]), nil); x["score"] != 0.0 {
		t.Fatalf("the try as the owner sees it: %v", x)
	}
	owner.want(200, "", "POST", fmt.Sprintf("%s/exams/%v/again", base, id), map[string]any{"user_id": deskID})

	v = desk.want(200, "", "POST", fmt.Sprintf("/work/exams/%v/start?lang=zh", id), nil)
	desk.want(200, "", "PUT", fmt.Sprintf("/work/exam-tries/%v/answers", v["id"]), map[string]any{"picked": right, "marked": []string{first}})
	if r := desk.want(200, "", "GET", fmt.Sprintf("/work/exam-tries/%v", v["id"]), nil); r["marked"].([]any)[0] != first {
		t.Fatalf("kept, marked: %v", r)
	}
	done = desk.want(200, "", "POST", fmt.Sprintf("/work/exam-tries/%v/submit", v["id"]), nil)
	if done["passed"] != true || done["score"] != 100.0 {
		t.Fatalf("all right: %v", done)
	}
	mine = desk.want(200, "", "GET", "/work/exams", nil)
	if len(mine["pending"].([]any)) != 0 || len(mine["certs"].([]any)) != 1 {
		t.Fatalf("passed, a certificate: %v", mine)
	}
	owner.want(409, "EXAM_PASSED", "POST", fmt.Sprintf("%s/exams/%v/again", base, id), map[string]any{"user_id": deskID})

	// copy, end, delete the copy
	cp := owner.want(200, "", "POST", fmt.Sprintf("%s/exams/%v/copy", base, id), nil)
	if cp["status"] != "draft" {
		t.Fatalf("a copy is a draft: %v", cp)
	}
	owner.want(200, "", "POST", fmt.Sprintf("%s/exams/%v/end", base, id), nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/exams/%v", base, cp["id"]), nil)
	if mine = desk.want(200, "", "GET", "/work/exams", nil); len(mine["certs"].([]any)) != 1 {
		t.Fatalf("ended: the certificate stays: %v", mine)
	}
}

// The third batch over HTTP (docs/TRAINING_EXAM_DESIGN.md §6.4, §6.5, §10):
// the day's three on the workbench, closed for the day; the owner's switch;
// a mock exam kept; a second phone turned away from an exam being taken.
func TestTrainingPracticeMoreOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d/training", f.branchID)
	for _, text := range []string{"上班先洗手", "围裙每天洗", "刀用完放回刀架", "生熟分开"} {
		owner.want(200, "", "POST", base+"/bank", map[string]any{"chapter": 0, "kind": "yesno", "text": text, "answer": []int{0}})
	}

	// the day's three
	d := desk.want(200, "", "GET", "/work/practice/daily", nil)["daily"].(map[string]any)
	if len(d["keys"].([]any)) != 3 {
		t.Fatalf("three today: %v", d)
	}
	p := desk.want(200, "", "GET", "/work/practice?lang=zh", nil)
	if fmt.Sprint(p["daily"].(map[string]any)["keys"]) != fmt.Sprint(d["keys"]) || p["hard"] == nil || p["mocks"] == nil {
		t.Fatalf("the same three with the questions: %v", p["daily"])
	}
	desk.want(422, "VALIDATION", "POST", "/work/practice/daily/close", map[string]any{"day": "today"})
	desk.want(200, "", "POST", "/work/practice/daily/close", map[string]any{"day": d["day"]})
	if d := desk.want(200, "", "GET", "/work/practice/daily", nil); d["daily"] != nil {
		t.Fatalf("closed: gone for the day: %v", d)
	}
	desk.want(403, "FORBIDDEN", "PUT", base+"/practice-settings", map[string]any{"daily": false})
	owner.want(200, "", "PUT", base+"/practice-settings", map[string]any{"daily": false})
	if l := owner.want(200, "", "GET", base, nil); l["daily"] != false {
		t.Fatalf("the library says off: %v", l["daily"])
	}

	// a mock exam of the whole bank
	m := desk.want(200, "", "POST", "/work/practice/mock", map[string]any{"total": 4, "rights": 3, "seconds": 50})
	if m["score"] != 75.0 || m["pass"] != 90.0 {
		t.Fatalf("3 of 4: 75, the default pass mark: %v", m)
	}
	desk.want(422, "VALIDATION", "POST", "/work/practice/mock", map[string]any{"total": 0, "rights": 0})
	if p := desk.want(200, "", "GET", "/work/practice", nil); len(p["mocks"].([]any)) != 1 {
		t.Fatalf("kept: %v", p["mocks"])
	}

	// an exam on one phone at a time
	e := owner.want(200, "", "POST", base+"/exams", map[string]any{"title": "上岗考试", "scope": []map[string]any{{"manual": 0, "n": 2}},
		"minutes": 10, "pass": 100, "tries": 2, "review": "all", "all_branches": true, "rules": []map[string]any{{"target": "all"}}})
	owner.want(200, "", "POST", fmt.Sprintf("%s/exams/%v/publish", base, e["id"]), nil)
	v := desk.want(200, "", "POST", fmt.Sprintf("/work/exams/%v/start?lang=zh&device=phone-a", e["id"]), nil)
	desk.want(409, "EXAM_OTHER_PHONE", "GET", fmt.Sprintf("/work/exam-tries/%v?device=phone-b", v["id"]), nil)
	desk.want(409, "EXAM_OTHER_PHONE", "PUT", fmt.Sprintf("/work/exam-tries/%v/answers", v["id"]), map[string]any{"picked": map[string][]int{}, "device": "phone-b"})
	desk.want(200, "", "PUT", fmt.Sprintf("/work/exam-tries/%v/answers", v["id"]), map[string]any{"picked": map[string][]int{}, "device": "phone-a", "leaves": 4})
	if r := desk.want(200, "", "GET", fmt.Sprintf("/work/exam-tries/%v?device=phone-a", v["id"]), nil); r["leaves"] != 4.0 {
		t.Fatalf("the leaves kept: %v", r["leaves"])
	}
	desk.want(200, "", "POST", fmt.Sprintf("/work/exam-tries/%v/submit", v["id"]), nil)
	sc := owner.want(200, "", "GET", base+"/exam-scores", nil)
	for _, row := range sc["people"].([]any) {
		row := row.(map[string]any)
		if c, ok := row["cells"].(map[string]any)[fmt.Sprint(e["id"])].(map[string]any); ok && c["state"] != "new" && c["flag"] != true {
			t.Fatalf("left 4 times: flagged: %v", c)
		}
	}
}
