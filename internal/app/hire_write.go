package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// AI 帮写职位描述 (docs/SECONDHAND_JOBS_DESIGN.md §7.2, third part): with the
// kind of job and the pay chosen, the store asks for a description; the
// model writes one from what is on the form, into the box, for the store
// to change before it posts. It goes through the writing help's model and
// daily cap (post_write.go), counted to the store.

// JobWriteIn is the form as it stands, and a few words of the store's own.
type JobWriteIn struct {
	JobIn
	Hint string `json:"hint"`
}

const jobWritePrompt = `You write the description of a job at a restaurant or shop, for a job board of a food ordering app.
Write in the language you are told: 3 to 5 short sentences, at most 200 characters for Chinese or Japanese, 500 for other languages.
Say what the work is, the hours and what comes with the job, from the form you are given and the owner's words; do not make up pay, perks, hours or anything not given.
Never ask for age, sex, looks, height, marriage, children, home town, race or religion; a language can be asked for.
Never ask the applicant to pay anything (deposit, training, uniform, check-up, agency fee). No phone numbers, WeChat, Telegram, LINE, WhatsApp, links or other ways to reach the store: applicants apply in the app.
No work abroad or in another city. Answer with the description only.`

var jobKindZh = map[string]string{"full": "全职", "part": "兼职", "hourly": "小时工"}
var payUnitZh = map[string]string{"hour": "小时", "day": "天", "month": "月"}

// WriteJob writes a job's description for a store. userID and actorName
// are the member of staff asking, for the usage page.
func (a *App) WriteJob(ctx context.Context, branchID, userID int64, actorName string, in JobWriteIn) (string, error) {
	in.Hint = strings.TrimSpace(in.Hint)
	in.Title = strings.TrimSpace(in.Title)
	switch {
	case utf8.RuneCountInString(in.Hint) > 200:
		return "", ErrValidation("at most 200 characters")
	case in.Category == "" || in.Title == "":
		return "", ErrValidation("choose the kind of job and give it a name first")
	case utf8.RuneCountInString(in.Title) > 20:
		return "", ErrValidation("the name is at most 20 characters")
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return "", err
	}
	model := a.postWriteModel(rules)
	if model == "" {
		return "", errAIWriteOff
	}
	var store, currency string
	if err := a.DB.QueryRow(ctx, `SELECT name, currency FROM branches WHERE id=$1`, branchID).Scan(&store, &currency); err != nil {
		if isNoRows(err) {
			return "", ErrNotFound
		}
		return "", err
	}
	var n int
	err = a.DB.QueryRow(ctx, `INSERT INTO post_writes (branch_id, day, n) VALUES ($1, current_date, 1)
		ON CONFLICT (branch_id, day) DO UPDATE SET n = post_writes.n + 1 WHERE post_writes.n < $2 RETURNING n`,
		branchID, rules.AIWriteDay).Scan(&n)
	if isNoRows(err) {
		return "", errAIWriteLimit
	}
	if err != nil {
		return "", err
	}
	pay := ""
	if in.PayMin > 0 {
		pay = fmtMoney(in.PayMin, currency)
		if in.PayMax > in.PayMin {
			pay += "–" + fmtMoney(in.PayMax, currency)
		}
		pay += " / " + in.PayUnit
	}
	ctx = withAIUse(ctx, AIUse{Feature: "job_write", BranchID: branchID, BrandID: in.BrandID, ActorKind: "staff", ActorID: userID, ActorName: actorName})
	if isStubModel(model) {
		// the tests' stand-in: the form back, shaped like a description
		a.aiGateway().recordStub(ctx, model, int64(300+utf8.RuneCountInString(in.Hint)), 60, false)
		text := fmt.Sprintf("%s招%s（%s）。", store, in.Title, jobKindZh[in.Kind])
		if in.PayMin > 0 {
			text += fmt.Sprintf("工资 %s–%s 每%s。", fmtMoney(in.PayMin, currency), fmtMoney(in.PayMax, currency), payUnitZh[in.PayUnit])
		}
		if in.Hint != "" {
			text += in.Hint + "。"
		}
		return cutText(text+"欢迎在这里投递，我们会尽快回复。", hireBodyMax), nil
	}
	shifts := []string{}
	for _, s := range in.Shifts {
		shifts = append(shifts, fmt.Sprintf("%s %s-%s", s.Name, s.Start, s.End))
	}
	lang := langNames[in.Lang]
	if lang == "" {
		lang = langNames["zh"]
	}
	ask, _ := json.Marshal(map[string]any{"language": lang, "store": store, "job_kind": in.Category, "job_name": in.Title,
		"type": in.Kind, "headcount": in.Headcount, "pay": pay, "pay_note": in.PayNote, "shifts": shifts, "hours_note": in.HoursNote,
		"days_a_week": in.DaysWeek, "hours_a_week": in.HoursWeek, "perks": in.Perks, "languages": in.Langs, "experience": in.Experience,
		"work_permit": map[string]string{"have": "needs the right to work here already", "help": "the store helps get a work permit and pays for it"}[in.Permit],
		"owner_typed": in.Hint})
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: jobWritePrompt, Parts: []aiPart{{Text: string(ask)}},
		MaxTokens: 600, Retries: 1, CacheSystem: true})
	if err != nil {
		return "", errAIWriteFailed
	}
	text := strings.TrimSpace(strings.Trim(strings.TrimSpace(res.Text), `"“”`))
	if text == "" || res.Stop == "refusal" {
		return "", errAIWriteFailed
	}
	return cutText(text, hireBodyMax), nil
}
