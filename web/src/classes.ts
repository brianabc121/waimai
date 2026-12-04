// Classes (课程名额, docs/SERVICE_DESIGN.md §5.11): the timetable's sessions,
// their seats and waitlists, as internal/app/classes.go sends them.
import { ApiError } from './api'
import { t } from './i18n'
import { dayLabel, dayOf, hm } from './service'
import './views/service/classStrings'

export interface MySeat { id: number; status: SeatStatus; wait_pos?: number; public_no?: string; order_token?: string }
export interface Seat {
  id: number; phone: string; name: string; status: SeatStatus; wait_no: number | null; online: boolean; by_store: boolean
  order_id: number | null; public_no: string; order_status: string; total: number; paid: boolean; pack_paid: number; pay_type: string
  created_at: string
  // the guest's card that pays this class (the one running out first), and a use a late cancel or a miss took
  card: string; card_left: number; card_uses: number; forfeited: number
}
export interface ClassSession {
  id: number; item_id: number; name: string; name_en: string; price: number
  staff_id: number | null; staff_name: string; resource_id: number | null; room_name: string
  starts_at: string; ends_at: string; seats: number; online_seats: number
  booked: number; online: number; attended: number; waiting: number
  series_id: number | null; note: string; cancelled: boolean; cancel_reason: string
  // guests: the online seats left, whether the waitlist still takes them, their own seat
  left: number; wait_open: boolean; mine?: MySeat
  roster?: Seat[]; branch_id?: number; timezone?: string
}
export interface ClassItem { id: number; name: string; name_en: string; price: number; minutes: number; staff_need: number; staff_ids: number[]; room_kinds: number[]; online: boolean; published: boolean }
export interface ClassRules { wait_min: number; late_min: number; deduct: boolean }
export interface ClassWeek { from: string; days: number; timezone: string; sessions: ClassSession[]; items: ClassItem[]; rules: ClassRules }
export interface StoreClasses { from: string; days: number; timezone: string; sessions: ClassSession[]; rules: ClassRules }
export interface SeatResult { seat_id: number; status: SeatStatus; wait_pos?: number; order?: { order_id: number; public_no: string; access_token: string; status: string } }

export const SEAT_STATUSES = ['booked', 'waitlist', 'attended', 'cancelled', 'late_cancel', 'no_show', 'wait_expired'] as const
export type SeatStatus = typeof SEAT_STATUSES[number]
export const seatText = (s: string) => t('cl.st.' + s)
export const seatTone = (s: string) => ({ booked: 'info', waitlist: 'warn', attended: 'ok', cancelled: '', late_cancel: 'bad', no_show: 'bad', wait_expired: '' } as Record<string, string>)[s] ?? ''
// a seat still in the class (or waiting for one)
export const liveSeat = (s: string) => s === 'booked' || s === 'attended' || s === 'waitlist'

// sessions by the store's day, in the order of the days
export function byDay(list: ClassSession[], tz: string): { day: string; label: string; sessions: ClassSession[] }[] {
  const out = new Map<string, ClassSession[]>()
  for (const c of list) {
    const d = dayOf(c.starts_at, tz)
    out.set(d, [...(out.get(d) ?? []), c])
  }
  return [...out.entries()].map(([day, sessions]) => ({ day, label: dayLabel(day), sessions }))
}
export const timeText = (c: ClassSession, tz: string) => `${hm(c.starts_at, tz)}–${hm(c.ends_at, tz)}`
// "2 小时": the store's cuts in hours (to a tenth)
export const hours = (min: number) => Math.round(min / 6) / 10

// classErr is a class error in the page's words.
export function classErr(e: unknown): string {
  if (e instanceof ApiError) {
    const k = 'cl.err.' + e.code
    const v = t(k)
    if (v !== k) return v
  }
  return (e as Error).message
}
