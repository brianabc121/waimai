package app

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 消息助手下发 (连锁店第五批下②, docs/CHAIN_DESIGN.md §13, §24.21).
//
// The assistant's switch and when it answers are one more setting of the
// head office's template (key assist, hq_settings.go). Its questions and
// answers (总部通用问答) are kept once for the merchant (assist_faqs with
// merchant_id) and every store's assistant reads them besides its own, at
// once, without a hand-down: nothing in them is a store's to differ on, and
// a store's knowledge (learning, merging, tidying, its limit) never sees or
// changes them. The store sees them on its knowledge tab, read only.

// hqAssistFAQMax is how many questions a head office keeps.
const hqAssistFAQMax = 100

// HQAssistFAQs is the head office's questions and answers.
type HQAssistFAQs struct {
	FAQs    []AssistFAQ `json:"faqs"`
	Max     int         `json:"max"`
	CanEdit bool        `json:"can_edit"`
}

func hqFAQsOf(ctx context.Context, q Querier, merchantID int64) ([]AssistFAQ, error) {
	out := []AssistFAQ{}
	err := rowsEach(ctx, q, `SELECT id, question, answer, sort FROM assist_faqs WHERE merchant_id=$1 ORDER BY sort, id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var f AssistFAQ
			if err := r.Scan(&f.ID, &f.Question, &f.Answer, &f.Sort); err != nil {
				return err
			}
			out = append(out, f)
			return nil
		})
	return out, err
}

// HQAssistFAQsOf lists them for the head office's 下发设置 page.
func (a *App) HQAssistFAQsOf(ctx context.Context, s *HQScope) (*HQAssistFAQs, error) {
	if !s.Can(PermHQSettings) {
		return nil, errHQForbidden
	}
	faqs, err := hqFAQsOf(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	return &HQAssistFAQs{FAQs: faqs, Max: hqAssistFAQMax, CanEdit: hqSettingsWritable(s) == nil}, nil
}

// HQSaveAssistFAQ adds (id 0) or changes one; every store's assistant uses
// it from the next message.
func (a *App) HQSaveAssistFAQ(ctx context.Context, s *HQScope, userID int64, f AssistFAQ) (*AssistFAQ, error) {
	if err := hqSettingsWritable(s); err != nil {
		return nil, err
	}
	f.Question, f.Answer = strings.TrimSpace(f.Question), strings.TrimSpace(f.Answer)
	if f.Question == "" || f.Answer == "" || utf8.RuneCountInString(f.Question) > 200 || utf8.RuneCountInString(f.Answer) > 1000 {
		return nil, ErrValidation("a question has 1 to 200 characters and its answer 1 to 1000")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if f.ID == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM assist_faqs WHERE merchant_id=$1`, s.MerchantID).Scan(&n); err != nil {
				return err
			}
			if n >= hqAssistFAQMax {
				return ErrValidation(fmt.Sprintf("%d questions at most", hqAssistFAQMax))
			}
			if err := tx.QueryRow(ctx, `INSERT INTO assist_faqs (merchant_id, question, answer, sort, updated_by)
				VALUES ($1,$2,$3, COALESCE((SELECT max(sort)+1 FROM assist_faqs WHERE merchant_id=$1), 0), $4) RETURNING id, sort`,
				s.MerchantID, f.Question, f.Answer, userID).Scan(&f.ID, &f.Sort); err != nil {
				return err
			}
		} else {
			err := tx.QueryRow(ctx, `UPDATE assist_faqs SET question=$3, answer=$4, updated_by=$5, updated_at=now()
				WHERE id=$1 AND merchant_id=$2 RETURNING sort`, f.ID, s.MerchantID, f.Question, f.Answer, userID).Scan(&f.Sort)
			if isNoRows(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, userID, "assist_faq.saved", map[string]any{"id": f.ID, "question": f.Question})
	})
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// HQDeleteAssistFAQ takes one away from every store's assistant.
func (a *App) HQDeleteAssistFAQ(ctx context.Context, s *HQScope, userID, id int64) error {
	if err := hqSettingsWritable(s); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var q string
		err := tx.QueryRow(ctx, `DELETE FROM assist_faqs WHERE id=$1 AND merchant_id=$2 RETURNING question`, id, s.MerchantID).Scan(&q)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, userID, "assist_faq.deleted", map[string]any{"id": id, "question": q})
	})
}

// storeHQFAQs are the head office's questions a store's assistant reads,
// for its knowledge tab.
func storeHQFAQs(ctx context.Context, q Querier, branchID int64) ([]AssistFAQ, error) {
	var mid int64
	if err := q.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&mid); err != nil {
		return nil, err
	}
	return hqFAQsOf(ctx, q, mid)
}
