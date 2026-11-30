package app

import (
	"context"
	"strconv"
	"strings"
)

// 消息助手回本店职位 (docs/SECONDHAND_JOBS_DESIGN.md §13): a customer asks
// a store "你们招人吗" in its chat; the assistant answers with the store's
// open jobs as cards. It never answers in an application's conversation:
// that is people talking (Q24).

// assistHireJob is an open job as the reply's model reads it.
type assistHireJob struct {
	ID    string `json:"id"` // j1, j2…: what cards name
	Title string `json:"title"`
	Kind  string `json:"type"` // full, part, hourly
	Pay   string `json:"pay"`
	id    int64
}

// jobWords: the customer asks whether the store is hiring.
var jobWords = []string{"招人", "招聘", "招工", "请人", "缺人", "找工作", "有工作", "兼职", "全职", "应聘", "职位", "打工", "招不招", "要人吗",
	"hiring", "job", "vacanc", "work here", "part-time", "part time", "full-time", "recruit",
	"รับสมัคร", "หางาน", "tuyển", "việc làm", "empleo", "trabajo", "emploi", "вакан", "求人", "アルバイト", "バイト"}

func asksJobs(text string) bool { return containsAny(strings.ToLower(text), jobWords) }

// assistJobs looks the store's open jobs up when the customer's latest
// words ask about them: at most three, newest first.
func (a *App) assistJobs(ctx context.Context, w *assistWorld) error {
	w.jobs = nil
	if w.c.Kind != "store" || w.branch == nil {
		return nil
	}
	l := w.lastCustomer()
	if l == nil || !asksJobs(l.Text) {
		return nil
	}
	refs, err := a.storeOpenJobs(ctx, w.branch.ID, assistMaxCards)
	if err != nil {
		return err
	}
	views, err := a.CardViews(ctx, CardViewer{Kind: "customer", CustomerID: w.c.CustomerID}, refs, w.lang())
	if err != nil {
		return err
	}
	w.jobs = []assistHireJob{}
	for _, v := range views {
		if v.State != "ok" {
			continue
		}
		pay := fmtMoney(v.Price, v.Currency)
		if v.Value > v.Price {
			pay += "–" + fmtMoney(v.Value, v.Currency)
		}
		w.jobs = append(w.jobs, assistHireJob{ID: "j" + strconv.Itoa(len(w.jobs)+1), Title: v.Name, Kind: v.JobKind, Pay: pay + " / " + v.Unit, id: v.ID})
	}
	return nil
}
