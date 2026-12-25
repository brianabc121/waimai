package app_test

import (
	"context"
	"testing"
)

// Rows that are cleaned up, or found by the batch or document they are of,
// are found through an index (docs/RECOMPUTE_DESIGN.md CF1–CF3): without
// one, taking an order read every dish of every store, and every chat
// message deleted read every message there is. A new column that points at
// one of these tables needs its index too.
func TestNoWholeTableForOneRow(t *testing.T) {
	need(t)
	const missing = `SELECT c.conrelid::regclass || '.' || a.attname
		FROM pg_constraint c JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.contype = 'f' AND c.connamespace = 'public'::regnamespace AND (c.confrelid = ANY($1::regclass[])
				OR (c.conrelid, a.attname) IN (('order_items'::regclass, 'batch_id'), ('stock_moves'::regclass, 'doc_id')))
			AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.conrelid AND i.indisvalid AND i.indkey[0] = c.conkey[1]
				AND (i.indpred IS NULL OR pg_get_expr(i.indpred, i.indrelid) = '(' || quote_ident(a.attname) || ' IS NOT NULL)'))
		ORDER BY 1`
	cleaned := []string{"chat_messages", "support_messages", "rider_messages", "deal_messages", "chat_group_messages",
		"post_comments", "news_comments"}
	rows, err := testApp.DB.Query(context.Background(), missing, cleaned)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var col string
		noErr(t, rows.Scan(&col))
		t.Errorf("%s has no index: add one in the migration that adds the column", col)
	}
	noErr(t, rows.Err())
}
