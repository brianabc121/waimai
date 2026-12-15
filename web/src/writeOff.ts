// A write-off of batches as they are (one tap from 临期和过期,
// docs/INVENTORY_DESIGN.md §13), with the reason chosen by its code. Kept
// apart from the texts so it can be tested on its own.
import type { StockBatch } from './stock'

// more: how many batches did not fit (a write-off holds WASTE_LINES lines):
// the form says so, and they are written off with the next (review 5b80f72
// F05a-16: only the first 20 went, with no word of the rest)
export interface WastePrefill { lines: { stock_item_id: number; qty: number; batch_id?: number; expires_on?: string }[]; reason?: string; more?: number }
export const WASTE_LINES = 20
export const writeOff = (bs: Pick<StockBatch, 'id' | 'stock_item_id' | 'left' | 'expires_on' | 'days'>[]): WastePrefill => ({
  reason: bs.some(b => b.days < 0) ? 'expired' : undefined,
  lines: bs.slice(0, WASTE_LINES).map(b => ({ stock_item_id: b.stock_item_id, qty: b.left, batch_id: b.id, expires_on: b.expires_on })),
  more: Math.max(0, bs.length - WASTE_LINES) || undefined,
})
