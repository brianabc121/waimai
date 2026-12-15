// The platform's page of stickers: what the server answers, and small helpers.
import { ApiError } from '../../api'
import { has, isZh, t } from '../../i18n'
import './stickerAdminStrings'
import { storeDay } from '../../storeDay'

export interface AdminSticker {
  id: number; kind: 'static' | 'gif'; name: string; meaning: string; status: string; state: string; builtin?: boolean
  pack_id: number | null; cats: number[]; tags: string[]; emojis: string[]; langs: string[]
  customer_send: 'default' | 'yes' | 'no'; store_send: 'default' | 'member' | 'all'; hot: '' | 'pin' | 'out'
  show_from: string | null; show_to: string | null; still_ms: number; w: number; h: number; ms: number; frames: number
  orig_name: string; orig_mime: string; orig_size: number; sent_7: number; sent_7_customer: number; sent_7_store: number; sent_all: number
  created_at: string; delete_reason?: string; url?: string; panel?: string; still?: string; gif?: string
  files?: { role: string; mime: string; size: number; w: number; h: number }[]
}
export interface AdminStickerPage { items: AdminSticker[]; total: number; page: number; size: number }
export interface StickerRef { id: number; name: string; panel?: string; like?: number; deleted?: boolean }
export interface StickerUploaded {
  ok: boolean; sticker?: AdminSticker; problems: string[]; dup?: StickerRef; like: StickerRef[]
  mime?: string; w: number; h: number; ms: number; frames: number; size: number; files: { role: string; mime: string; size: number }[]
}
// a row of the sheet that comes with an upload, as the server read it
export interface StickerSheetRow { line: number; file: string; name?: string; meaning?: string; tags: string[]; cats: number[]; pack_id?: number; problems: string[] }
// what a model suggests for one (Q18)
export interface StickerSuggestion { name: string; meaning: string; tags: string[]; cats: number[]; model: string }
export interface StickerAIState { on: boolean; ready: boolean }
export interface AdminPack { id: number; name: string; builtin?: boolean; icon_id: number | null; icon?: string; sort: number; status: string; show_from: string | null; show_to: string | null; customer_ok: boolean; count: number }
export interface AdminCat { id: number; name: string; cover_id: number | null; cover?: string; sort: number; status: string; show_from: string | null; show_to: string | null; filters: string[]; tags: string[]; count: number }

// side says the server's two-language words in the page's language: "中文 / English"
export function side(s: string): string {
  const i = s.indexOf(' / ')
  if (i < 0) return s
  return isZh() ? s.slice(0, i) : s.slice(i + 3)
}
// aiError says why a model gave no suggestion, in the page's language
export function aiError(e: unknown): string {
  if (e instanceof ApiError && has('ad.stk.e_' + e.code)) return t('ad.stk.e_' + e.code)
  return (e as Error)?.message ?? ''
}
export function size(n: number): string {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' MB'
  if (n >= 1024) return Math.round(n / 1024) + ' KB'
  return n + ' B'
}
// the date of an <input type="date">, and back: both on this computer's
// clock, so a day saved reads back as that day east of UTC too (review
// 5b80f72 F07b-3)
export const dateIn = (s: string | null) => s ? storeDay(s) : ''
export const dateOut = (s: string) => s ? new Date(s + 'T00:00:00').toISOString() : null
export const words = (s: string) => s.split(/[,，、\n]/).map(x => x.trim()).filter(Boolean)
