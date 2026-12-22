// A write-off of batches as they are (one tap from 临期和过期,
// docs/INVENTORY_DESIGN.md §13), with the reason chosen by its code. Kept
// apart from the texts so it can be tested on its own.
import type { StockBatch } from './stock'

// more: how many batches did not fit (a write-off holds WASTE_LINES lines):
// the form says so, and they are written off with the next (review 5b80f72
// F05a-16: only the first 20 went, with no word of the rest)
// held: how many batches were left out because a write-off that waits for
// a manager names all of them already (waiting, the server's count: such a
// write-off moves nothing until it is approved). A batch is written off for
// what is free of it. Tapping again took the same 20 batches a second time,
// and both write-offs approved took the goods out twice (review 21f1e0c
// F05a+F05b-14).
export interface WastePrefill { lines: { stock_item_id: number; qty: number; batch_id?: number; expires_on?: string }[]; reason?: string; more?: number; held?: number }
export const WASTE_LINES = 20
type Batch = Pick<StockBatch, 'id' | 'stock_item_id' | 'left' | 'expires_on' | 'days' | 'waiting'>
// batchFree is what of a batch no waiting write-off names
export const batchFree = (b: Pick<StockBatch, 'left' | 'waiting'>) => Math.max(0, b.left - (b.waiting ?? 0))
export const writeOff = (bs: Batch[]): WastePrefill => {
  const open = bs.filter(b => batchFree(b) > 0)
  return {
    reason: open.some(b => b.days < 0) ? 'expired' : undefined,
    lines: open.slice(0, WASTE_LINES).map(b => ({ stock_item_id: b.stock_item_id, qty: batchFree(b), batch_id: b.id, expires_on: b.expires_on })),
    more: Math.max(0, open.length - WASTE_LINES) || undefined,
    held: bs.length - open.length || undefined,
  }
}
