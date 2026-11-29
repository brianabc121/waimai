package app

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// The stand-in model of the learning and upkeep steps (ASSISTANT_MODEL=stub):
// fixed, plain answers, so that the tests and the browser tests see the
// whole of learning without a model service.
//
//	learn: a member of staff's line after the customer's question is its
//	  answer; a line that says otherwise ("不是", "其实", "actually") after
//	  the assistant answered, and a rating's note, are corrections
//	learn_judge: a trial agrees when it says mostly the staff's words
//	compress: a group becomes its first question, the others as wordings,
//	  and the latest answer ("stubnewfact" adds a number)
//	replay: the same when the answers share most words ("stubreplay": not)
//	gaps: the questions by their first characters

var stubCorrectWords = []string{"不是", "不对", "其实", "改成", "改了", "现在", "actually", "not ", "no longer"}

func learnStub(w *assistWorld, kind string) (string, bool) {
	var out any
	switch kind {
	case "learn":
		in, ok := w.stubIn.(learnInput)
		if !ok {
			return "", false
		}
		out = stubLearn(in)
	case "learn_judge":
		in, ok := w.stubIn.(learnJudgeIn)
		if !ok {
			return "", false
		}
		res := []map[string]any{}
		staff := faqTokens(in.StaffWords)
		for _, tr := range in.Trials {
			ans, _ := tr["answer"].(string)
			agree := faqScore(ans, staff) >= 0.4 || faqScore(in.StaffWords, faqTokens(ans)) >= 0.4
			res = append(res, map[string]any{"n": tr["n"], "agrees": agree, "oversteps": moneyRe.MatchString(ans), "why": "stub"})
		}
		out = map[string]any{"results": res}
	case "compress":
		in, ok := w.stubIn.(kbMergeIn)
		if !ok || len(in.Pieces) == 0 {
			return "", false
		}
		o := kbMergeOut{Variants: []string{}}
		for i, p := range in.Pieces {
			q, _ := p["question"].(string)
			if i == 0 {
				o.Question = q
			} else if q != "" {
				o.Variants = append(o.Variants, q)
			}
			if vs, ok := p["other_wordings"].([]string); ok {
				o.Variants = append(o.Variants, vs...)
			}
			o.Answer, _ = p["answer"].(string)
			if strings.Contains(o.Answer, "stubnewfact") {
				o.Answer += " 99"
			}
		}
		if in.Kind == "rule" {
			o.Question, o.Variants = "", []string{}
		}
		out = o
	case "replay":
		in, ok := w.stubIn.(kbReplayIn)
		if !ok {
			return "", false
		}
		b, af := strings.Join(in.Before, " "), strings.Join(in.After, " ")
		same := !strings.Contains(in.Question, "stubreplay") && faqScore(af, faqTokens(b)) >= 0.5
		out = kbReplayOut{Same: same, Why: "stub"}
	case "gaps":
		in, ok := w.stubIn.(assistGapsIn)
		if !ok {
			return "", false
		}
		type g struct {
			Question string   `json:"question"`
			Count    int      `json:"count"`
			Examples []string `json:"examples"`
		}
		var gaps []*g
		by := map[string]*g{}
		for _, q := range in.Questions {
			r := []rune(normQ(q["text"]))
			key := string(r[:min(len(r), 4)])
			if by[key] == nil {
				by[key] = &g{Question: q["text"], Examples: []string{}}
				gaps = append(gaps, by[key])
			}
			by[key].Count++
			if len(by[key].Examples) < 3 {
				by[key].Examples = append(by[key].Examples, q["id"])
			}
		}
		if len(gaps) > 5 {
			gaps = gaps[:5]
		}
		out = map[string]any{"gaps": gaps}
	default:
		return "", false
	}
	b, _ := json.Marshal(out)
	return string(b), true
}

func stubLearn(in learnInput) learnOut {
	var o learnOut
	lastCust, lastCustID := "", ""
	botSince := false // the assistant answered since the customer last wrote
	best := func(text string) string {
		id, top := "", 0.3
		for _, k := range in.Knowledge {
			if s := faqScore(k["answer"]+" "+k["question"], faqTokens(text)); s >= top {
				id, top = k["id"], s
			}
		}
		if id == "" && len(in.Knowledge) == 1 {
			id = in.Knowledge[0]["id"]
		}
		return id
	}
	lastBot := ""
	for _, l := range in.Conversation {
		text := strings.TrimSpace(l["text"])
		switch l["from"] {
		case "customer":
			if !strings.HasPrefix(text, "[") {
				lastCust, lastCustID = text, l["id"]
			}
			botSince = false
		case "assistant":
			botSince, lastBot = true, text
		case "staff":
			if utf8.RuneCountInString(text) < 4 {
				continue
			}
			general := !strings.Contains(text, "stuboneoff")
			if l["id"] == "note" || (botSince && containsAny(strings.ToLower(text), stubCorrectWords)) {
				fix := ""
				if len(in.Knowledge) > 0 {
					fix = best(lastBot + " " + text)
				}
				newAnswer := ""
				if fix != "" {
					newAnswer = text
					o.Wrong = append(o.Wrong, fix)
				}
				o.Corrections = append(o.Corrections, struct {
					Text      string   `json:"text"`
					From      []string `json:"from"`
					Fixes     string   `json:"fixes"`
					NewAnswer string   `json:"new_answer"`
					General   bool     `json:"general"`
				}{Text: text, From: []string{l["id"]}, Fixes: fix, NewAnswer: newAnswer, General: general})
				continue
			}
			if lastCust == "" {
				continue
			}
			o.FAQs = append(o.FAQs, struct {
				Question   string   `json:"question"`
				Answer     string   `json:"answer"`
				AnswerFrom []string `json:"answer_from"`
				AskedIn    []string `json:"asked_in"`
				General    bool     `json:"general"`
			}{Question: lastCust, Answer: text, AnswerFrom: []string{l["id"]}, AskedIn: []string{lastCustID}, General: general})
			lastCust = ""
		}
	}
	if o.Wrong == nil {
		o.Wrong = []string{}
	}
	return o
}
