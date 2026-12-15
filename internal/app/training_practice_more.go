package app

// Training exams, the third batch: more of practice (docs/TRAINING_EXAM_DESIGN.md
// §6.1 易错题, §6.4 每日 3 题, §6.5 模拟考试).

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// the store's hardest questions (§6.1 "易错题")
	practiceHardMax = 20
	// a person's mock exams kept (§6.5), each merchant's; and those of the
	// last 30 days for its table, at most so many
	mockKeep   = 10
	mockKeep30 = 300
	// three questions a day (§6.4)
	dailyN = 3
	// a question not done for this long comes before new ones (§6.4)
	dailyStale = 7 * 24 * time.Hour
	// the pass mark of a mock exam of the whole bank
	mockPassAll = 90
)

// PracticeDaily are the person's three questions of the day (§6.4).
type PracticeDaily struct {
	Day    string   `json:"day"`
	Keys   []string `json:"keys"`
	Closed bool     `json:"closed"`
}

// MockScore is a mock exam done (§6.5): the person's own.
type MockScore struct {
	ID      int64     `json:"id"`
	Exam    *int64    `json:"exam"`
	Total   int       `json:"total"`
	Rights  int       `json:"rights"`
	Score   int       `json:"score"`
	Pass    int       `json:"pass"`
	Seconds int       `json:"seconds"`
	At      time.Time `json:"at"`
}

// practiceMore adds the hardest questions, the day's three and the mock
// exams to what the person practises.
func (a *App) practiceMore(ctx context.Context, u *User, out *TrainingPractice, pool []bankQuestion) error {
	out.Hard, out.Mocks = []string{}, []MockScore{}
	if len(pool) == 0 {
		return nil
	}
	merchants := []int64{}
	for _, q := range pool {
		if !slices.Contains(merchants, q.Merchant) {
			merchants = append(merchants, q.Merchant)
		}
	}
	// the hardest: the lowest share right, of those answered enough
	type hard struct {
		key  string
		rate int
	}
	var hards []hard
	for _, m := range merchants {
		st, err := questionStats(ctx, a.DB, m)
		if err != nil {
			return err
		}
		for _, q := range pool {
			if q.Merchant != m {
				continue
			}
			if r := bankRate(st[q.Key]); r != nil && *r < 100 {
				hards = append(hards, hard{q.Key, *r})
			}
		}
	}
	slices.SortStableFunc(hards, func(x, y hard) int { return x.rate - y.rate })
	for i := 0; i < len(hards) && i < practiceHardMax; i++ {
		out.Hard = append(out.Hard, hards[i].key)
	}
	// the mock exams
	rows, err := a.DB.Query(ctx, `SELECT id, exam_id, total, rights, score, pass, seconds, at FROM training_mocks
		WHERE user_id=$1 ORDER BY at DESC LIMIT $2`, u.ID, mockKeep)
	if err != nil {
		return err
	}
	out.Mocks, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MockScore, error) {
		var m MockScore
		return m, r.Scan(&m.ID, &m.Exam, &m.Total, &m.Rights, &m.Score, &m.Pass, &m.Seconds, &m.At)
	})
	if err != nil {
		return err
	}
	d, err := a.practiceDaily(ctx, u, pool, merchants)
	out.Daily = d
	return err
}

// practiceDaily draws the person's three questions of the day once (§6.4):
// the wrong ones due again (a day, three days, a week after), then those not
// done for longest, then new ones. Off when no merchant of theirs has it on.
func (a *App) practiceDaily(ctx context.Context, u *User, pool []bankQuestion, merchants []int64) (*PracticeDaily, error) {
	// the day of a store the person works at (not one deleted, not one of
	// someone else's), and only the questions of merchants that have it on
	// (review 5b80f72 B17a-14)
	var merchant int64
	var tz string
	err := a.DB.QueryRow(ctx, `SELECT m.id, b.timezone FROM merchants m
		JOIN branches b ON b.merchant_id = m.id AND b.deleted_at IS NULL
		JOIN user_branch_roles r ON r.branch_id = b.id AND r.user_id = $2
		WHERE m.id = ANY($1) AND m.training_daily
		ORDER BY m.id, b.id LIMIT 1`, merchants, u.ID).Scan(&merchant, &tz)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM merchants WHERE id = ANY($1) AND training_daily`, merchants)
	if err != nil {
		return nil, err
	}
	on, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	pool = slices.DeleteFunc(slices.Clone(pool), func(q bankQuestion) bool { return !slices.Contains(on, q.Merchant) })
	day := practiceDay(time.Now(), tz)
	d := &PracticeDaily{Day: day}
	err = a.DB.QueryRow(ctx, `SELECT keys, closed FROM training_daily WHERE user_id=$1 AND day=$2`, u.ID, day).Scan(&d.Keys, &d.Closed)
	if err == nil {
		return d, nil
	}
	if !isNoRows(err) {
		return nil, err
	}
	mine, err := practiceMine(ctx, a.DB, u.ID, nil)
	if err != nil {
		return nil, err
	}
	d.Keys = dailyKeys(pool, mine, time.Now())
	if len(d.Keys) == 0 {
		return nil, nil
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO training_daily (user_id, day, merchant_id, keys) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, day) DO NOTHING`, u.ID, day, merchant, d.Keys)
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT keys, closed FROM training_daily WHERE user_id=$1 AND day=$2`, u.ID, day).Scan(&d.Keys, &d.Closed)
	return d, err
}

// dailyWait is how long a wrong question waits before it is asked again:
// a day, then three, then a week (§6.4), by the right answers since.
func dailyWait(streak int) time.Duration {
	switch streak {
	case 0:
		return 24 * time.Hour
	case 1:
		return 3 * 24 * time.Hour
	}
	return 7 * 24 * time.Hour
}

// dailyKeys picks the day's three (§6.4): the wrong ones due again, those
// not done for a week, new ones, then those done lately.
func dailyKeys(pool []bankQuestion, mine map[string]PracticeMine, now time.Time) []string {
	type cand struct {
		key  string
		rank int
		at   time.Time
	}
	var list []cand
	for _, q := range pool {
		m, done := mine[q.Key]
		switch {
		case !done || m.Answered == 0:
			list = append(list, cand{q.Key, 2, time.Time{}})
		case m.Book && m.WrongAt != nil:
			if due := m.WrongAt.Add(dailyWait(m.Streak)); !due.After(now) {
				list = append(list, cand{q.Key, 0, due})
			}
		case !m.Book:
			// done before: those not done for a week, the longest ago first;
			// done lately, after the new ones
			at := time.Time{}
			if m.LastAt != nil {
				at = *m.LastAt
			}
			rank := 1
			if at.After(now.Add(-dailyStale)) {
				rank = 3
			}
			list = append(list, cand{q.Key, rank, at})
		}
	}
	slices.SortStableFunc(list, func(x, y cand) int {
		if x.rank != y.rank {
			return x.rank - y.rank
		}
		return x.at.Compare(y.at)
	})
	out := []string{}
	for i := 0; i < len(list) && i < dailyN; i++ {
		out = append(out, list[i].key)
	}
	return out
}

// DailyOf is the day's three alone, for the strip on the workbench (§6.4):
// nil when it is off, there is nothing to ask, or it was closed today.
func (a *App) DailyOf(ctx context.Context, u *User) (*PracticeDaily, error) {
	pool, _, err := a.practicePool(ctx, u)
	if err != nil || len(pool) == 0 {
		return nil, err
	}
	merchants := []int64{}
	for _, q := range pool {
		if !slices.Contains(merchants, q.Merchant) {
			merchants = append(merchants, q.Merchant)
		}
	}
	d, err := a.practiceDaily(ctx, u, pool, merchants)
	if err != nil || d == nil || d.Closed {
		return nil, err
	}
	return d, nil
}

// CloseDaily: the day's three are done, or closed by hand; they do not come
// back today (§6.4).
func (a *App) CloseDaily(ctx context.Context, u *User, day string) error {
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return ErrValidation("day: YYYY-MM-DD")
	}
	_, err := a.DB.Exec(ctx, `UPDATE training_daily SET closed=true WHERE user_id=$1 AND day=$2`, u.ID, day)
	return err
}

// MockInput is a mock exam done on the phone (§6.5). The phone drew it from
// the questions the person practises (never the exam-only ones) and judged
// it; the answers themselves go as practice answers.
type MockInput struct {
	Exam    *int64 `json:"exam"` // nil: the whole bank
	Total   int    `json:"total"`
	Rights  int    `json:"rights"`
	Seconds int    `json:"seconds"`
}

// SaveMock keeps a mock exam done: the person's last ten.
func (a *App) SaveMock(ctx context.Context, u *User, in MockInput) (*MockScore, error) {
	if in.Total < 1 || in.Total > 100 || in.Rights < 0 || in.Rights > in.Total {
		return nil, ErrValidation("1 to 100 questions, as many right at most")
	}
	in.Seconds = min(max(in.Seconds, 0), 24*3600)
	pool, _, err := a.practicePool(ctx, u)
	if err != nil {
		return nil, err
	}
	if len(pool) == 0 {
		return nil, ErrNotFound
	}
	merchant, pass := pool[0].Merchant, mockPassAll
	if in.Exam != nil {
		// an exam of theirs: its merchant, its pass mark
		if err := a.DB.QueryRow(ctx, `SELECT e.merchant_id, e.pass FROM training_exams e
			JOIN training_exam_takers t ON t.exam_id = e.id AND t.user_id = $2
			WHERE e.id = $1 AND e.deleted_at IS NULL AND e.status <> 'draft'`, *in.Exam, u.ID).Scan(&merchant, &pass); err != nil {
			if isNoRows(err) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}
	m := &MockScore{Exam: in.Exam, Total: in.Total, Rights: in.Rights, Score: examScore(in.Rights, in.Total), Pass: pass, Seconds: in.Seconds}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO training_mocks (user_id, merchant_id, exam_id, total, rights, score, pass, seconds)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, at`, u.ID, merchant, in.Exam, m.Total, m.Rights, m.Score, m.Pass, m.Seconds).
			Scan(&m.ID, &m.At); err != nil {
			return err
		}
		// each merchant's own: the latest ten, and those of 30 days its
		// table counts (at most mockKeep30), so one merchant's mocks do not
		// push out another's and the month's count is all of them (review
		// 5b80f72 B17a-13)
		_, err := tx.Exec(ctx, `DELETE FROM training_mocks WHERE user_id=$1 AND merchant_id=$2 AND id NOT IN
			(SELECT id FROM training_mocks WHERE user_id=$1 AND merchant_id=$2 ORDER BY at DESC, id DESC LIMIT $3)
			AND (at <= now() - interval '30 days' OR id NOT IN
				(SELECT id FROM training_mocks WHERE user_id=$1 AND merchant_id=$2 ORDER BY at DESC, id DESC LIMIT $4))`,
			u.ID, merchant, mockKeep, mockKeep30)
		return err
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// SetPracticeDaily turns the three questions a day on or off (§8.3).
func (a *App) SetPracticeDaily(ctx context.Context, u *User, branchID int64, on bool) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	if !slices.Contains(s.manage, branchID) {
		return errForbiddenTraining
	}
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET training_daily=$2 WHERE id=$1`, s.merchant, on)
	return err
}

// mockSums are the mock exams of people of a merchant over 30 days, for
// the store's table (§6.5: how many and the best, never the answers).
func mockSums(ctx context.Context, q Querier, merchant int64, users []int64) (map[int64][2]int, error) {
	rows, err := q.Query(ctx, `SELECT user_id, count(*)::int, max(score) FROM training_mocks
		WHERE merchant_id=$1 AND user_id = ANY($2) AND at > now() - interval '30 days' GROUP BY user_id`, merchant, users)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][2]int{}
	for rows.Next() {
		var u int64
		var n, best int
		if err := rows.Scan(&u, &n, &best); err != nil {
			return nil, err
		}
		out[u] = [2]int{n, best}
	}
	return out, rows.Err()
}
