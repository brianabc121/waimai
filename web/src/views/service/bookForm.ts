// When a booking can be and what it comes to, as the server says
// (docs/SERVICE_STORE_STYLE_DESIGN.md FD12, FD13, FD18): the booking page and
// the panel beside the services on a computer ask the same way. The free
// times are asked for again when what is booked changes, the price once a
// time that is free for it is chosen.
import { computed, onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { ApiError, post } from '../../api'
import { t } from '../../i18n'
import { todayIn, type BookingEstimate, type BookingSoon, type ServiceLineInput, type SlotDay, type StoreBooking } from '../../service'
import { nextTimes, type BookPick, type PersonSlot } from './svcLook'

export type Where = 'visit' | 'home'
export interface Asked { lines: ServiceLineInput[]; where: Where; tz: string; days: number }

// how many days the page looks ahead: two weeks, or as far as the store takes bookings
export const daysAhead = (ahead: number) => Math.min(14, (ahead || 30) + 1)

// at is the day and time chosen, kept by the caller: a day with nothing free
// gives way to the first that has, a time no longer free is dropped (gone
// says which, until another is chosen).
export function useTimes(slug: () => string, asked: () => Asked | null, at: { day: string; time: string }) {
  const days = ref<SlotDay[]>([]), people = ref(new Map<string, string>()), loading = ref(false), error = ref(''), gone = ref('')
  const key = computed(() => { const a = asked(); return a ? JSON.stringify(a) : '' })
  // what the days are for: they stand for what is asked only once they are its own
  const answered = ref('')
  // the people's first times do not change with who is picked when there is one guest
  const whoKey = (a: Asked) => JSON.stringify({ ...a, lines: a.lines.map(l => l.guest === 1 && a.lines.every(x => x.guest === 1) ? { ...l, staff_id: 0 } : l) })
  let turn = 0, timer = 0, known = ''
  async function load(again = false) {
    const n = ++turn, a = asked(), k = key.value
    clearTimeout(timer)
    if (!a) { days.value = []; people.value = new Map(); known = answered.value = ''; loading.value = false; return }
    const who = whoKey(a)
    loading.value = true
    try {
      const r = await post<{ days: SlotDay[]; people?: PersonSlot[] }>(`/stores/${slug()}/booking/slots`,
        { from: todayIn(a.tz), days: a.days, lines: a.lines, where: a.where, people: again || who !== known })
      if (n !== turn) return
      days.value = r.days
      if (r.people) { people.value = nextTimes(r.people); known = who }
      const had = at.time
      if (!r.days.some(d => d.day === at.day && d.times.length)) at.day = r.days.find(d => d.times.length)?.day ?? ''
      if (had && !r.days.find(d => d.day === at.day)?.times.includes(had)) { at.time = ''; gone.value = had }
      error.value = ''
      answered.value = k
    } catch (e) { if (n === turn) error.value = bookError(e, a.where === 'home') }
    if (n === turn) loading.value = false
  }
  watch(key, () => { clearTimeout(timer); timer = window.setTimeout(load, days.value.length ? 250 : 0) }, { immediate: true })
  watch(() => at.time, x => { if (x) gone.value = '' })
  onBeforeUnmount(() => { turn++; clearTimeout(timer) })
  const first = computed(() => { const d = days.value.find(x => x.times.length); return d ? { day: d.day, time: d.times[0] } : null })
  return { days, people, loading, error, gone, first, settled: computed(() => !!key.value && answered.value === key.value), load }
}

// useSoonDays is a week of days with the first time each is free from (FD3):
// the store's shortest service's, read with the page, until something is
// picked; then asked for what was picked.
export interface SoonDay { day: string; first: string; full: boolean }
export function useSoonDays(of: () => { slug: string; soon: BookingSoon | null; info: StoreBooking | null; timezone: string; pick: BookPick }) {
  const mine = ref<SoonDay[] | null>(null)
  let turn = 0, timer = 0
  watch(() => JSON.stringify(of().pick.lines), () => {
    const n = ++turn
    clearTimeout(timer)
    if (!of().pick.lines.length) { mine.value = null; return }
    timer = window.setTimeout(async () => {
      const p = of(), lines = p.pick.lines.map(l => ({ guest: 1, item_id: l.item_id, option_ids: l.option_ids, staff_id: 0 }))
      const home = p.info && !p.info.settings.visit
      const r = await post<{ days: SlotDay[] }>(`/stores/${p.slug}/booking/slots`, { from: todayIn(p.timezone), days: 7, lines, where: home ? 'home' : 'visit' }).catch(() => null)
      if (n === turn && r) mine.value = r.days.map(d => ({ day: d.day, first: d.times[0] ?? '', full: d.full }))
    }, 300)
  }, { immediate: true })
  onBeforeUnmount(() => { turn++; clearTimeout(timer) })
  const days = computed<SoonDay[]>(() => mine.value ?? of().soon?.days ?? [])
  return { days, first: computed(() => days.value.find(d => d.first)) }
}

// body is what to ask the price of, null while it cannot be asked yet.
export function usePrice(slug: () => string, body: () => object | null, home: () => boolean) {
  const estimate: Ref<BookingEstimate | null> = ref(null), error = ref('')
  // the estimate asked for last: an answer for the time chosen before it is
  // dropped, so the card shows the time that will be booked (review 5b80f72
  // F08-9: 15:00 then 16:00 tapped could end with 15:00's card over a booking
  // for 16:00)
  let turn = 0, now: Promise<void> | null = null
  const key = computed(() => { const b = body(); return b ? JSON.stringify(b) : '' })
  async function ask() {
    const n = ++turn, b = body()
    estimate.value = null
    if (!b) return
    try {
      const e = await post<BookingEstimate>(`/stores/${slug()}/booking/estimate`, b)
      if (n === turn) { estimate.value = e; error.value = '' }
    } catch (e) { if (n === turn) error.value = bookError(e, home()) }
  }
  const price = () => now = ask()
  watch(key, () => void price(), { immediate: true })
  onBeforeUnmount(() => { turn++ })
  return { estimate, error, price, wait: async () => { await now } }
}

export function bookError(e: unknown, home: boolean): string {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'OUT_OF_ZONE') return t('hv.out_of_area')
  if (code === 'HOME_UNAVAILABLE' || code === 'HOME_UNDER_REVIEW') return t('hv.unavailable')
  if (code === 'VISIT_UNAVAILABLE') return t('hv.home_only')
  if (code === 'NOT_DONE_THERE') return t('hv.not_there')
  if (code === 'STAFF_UNAVAILABLE' && home) return t('hv.staff_not_home')
  return (e as Error).message
}
