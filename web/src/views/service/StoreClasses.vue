<script setup lang="ts">
// The store's timetable on its page (课表, docs/SERVICE_DESIGN.md §5.11;
// docs/SERVICE_STORE_STYLE_DESIGN.md FD22): a day at a time, the days of the
// week above with how many classes each has, and the seats left, in red when
// few are. Booking a seat makes its service order at once (paid at the
// store, mostly with a card); a full class takes a place on the waitlist
// until the store's cut, and the first one waiting gets a seat freed. The
// guest's own seats show here, to give up (late after the store's cut,
// which can take a use of their card when the store says so).
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, newKey, post } from '../../api'
import { cameAI, cameFrom } from '../../cameFrom'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { locale, money, pick, t } from '../../i18n'
import { tryToken } from '../../tryMode'
import { addDays, todayIn } from '../../service'
import { byDay, classErr, hours, seatText, timeText, type ClassSession, type SeatResult, type StoreClasses } from '../../classes'
import { dayName } from './svcWords'

const props = defineProps<{ slug: string; currency: string; canBook: boolean }>()
const route = useRoute(), router = useRouter()
const data = ref<StoreClasses | null>(null), error = ref(''), note = ref(''), busy = ref(0)
// a booking card of a class opens the timetable on its day (?day=)
const from = ref(typeof route.query.day === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(route.query.day) ? route.query.day : '')
const tz = computed(() => data.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
const m = (v: number) => money(v, props.currency)
async function load() {
  try { data.value = await get<StoreClasses>(`/stores/${props.slug}/classes?days=7&day=${from.value}`); error.value = '' } catch (e) { error.value = classErr(e) }
}
onMounted(async () => { await loadCustomer().catch(() => false); await load() })
watch(from, load)
const today = computed(() => todayIn(tz.value))
const days = computed(() => {
  const of = new Map(byDay(data.value?.sessions ?? [], tz.value).map(d => [d.day, d.sessions]))
  return data.value ? Array.from({ length: data.value.days }, (_, i) => { const day = addDays(data.value!.from, i); return { day, sessions: of.get(day) ?? [] } }) : []
})
// the day on show: the one tapped, else the first with a class to take still
const tapped = ref('')
const day = computed(() => {
  const has = days.value.filter(d => d.sessions.length)
  return (has.find(d => d.day === tapped.value) ?? has.find(d => d.sessions.some(c => !c.cancelled && !started(c) && (c.left > 0 || c.wait_open))) ?? has[0])?.day ?? ''
})
const shown = computed(() => days.value.find(d => d.day === day.value)?.sessions ?? [])
const FEW = 3
const rules = computed(() => data.value?.rules)

// what the store calls the guest, as on the booking page
const NAME_KEY = 'book-name'
const savedName = () => { try { return localStorage.getItem(NAME_KEY) ?? '' } catch { return '' } }
const backHere = () => route.fullPath.includes('tab=classes') ? route.fullPath : route.path + '?tab=classes'

async function book(c: ClassSession, wait = false) {
  if (!(await loadCustomer(true)) || !customer.verified) { void router.push(loginRoute(backHere(), props.slug)); return }
  let name = savedName()
  if (!name) {
    const v = prompt(t('cl.c.name_ask'), '')
    if (!v?.trim()) return
    name = v.trim()
    try { localStorage.setItem(NAME_KEY, name) } catch { /* private window */ }
  }
  busy.value = c.id; error.value = ''; note.value = ''
  try {
    const r = await post<SeatResult>(`/stores/${props.slug}/classes/${c.id}/seats`, { customer_name: name, lang: locale.value, waitlist: wait,
      try: tryToken(props.slug) || undefined, came_from: cameFrom() || undefined, came_ai: cameAI() || undefined }, { 'Idempotency-Key': newKey() })
    note.value = r.status === 'waitlist' ? t('cl.c.waiting_now', { n: r.wait_pos ?? 1 }) : t('cl.c.booked_now', { no: r.order?.public_no ?? '' })
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'CLASS_FULL' ? t('cl.c.just_full') : classErr(e)
  }
  busy.value = 0
  await load()
}
const late = (c: ClassSession) => !!rules.value && Date.now() >= new Date(c.starts_at).getTime() - rules.value.late_min * 60000
async function giveUp(c: ClassSession) {
  const waitingOnly = c.mine?.status === 'waitlist'
  const ask = waitingOnly ? t('cl.c.unwait_ask') : late(c) ? t(rules.value?.deduct ? 'cl.c.late_ask_deduct' : 'cl.c.late_ask') : t('cl.c.give_up_ask')
  if (!confirm(ask)) return
  busy.value = c.id; error.value = ''; note.value = ''
  try { await post(`/stores/${props.slug}/classes/${c.id}/seats/cancel`, {}); note.value = t(waitingOnly ? 'cl.c.unwaited' : 'cl.c.given_up') }
  catch (e) { error.value = classErr(e) }
  busy.value = 0
  await load()
}
const started = (c: ClassSession) => Date.now() >= new Date(c.starts_at).getTime()
const mine = (c: ClassSession) => c.mine && ['booked', 'attended', 'waitlist'].includes(c.mine.status) ? c.mine : null
</script>

<template>
  <section v-if="data && (data.sessions.length || from)" class="sc" :aria-label="t('cl.c.title')" data-testid="store-classes" data-help="svc-classes">
    <div class="strip">
      <button v-if="from" type="button" class="wk" @click="from = ''">‹ {{ t('cl.c.this_week') }}</button>
      <button v-for="d in days" :key="d.day" type="button" class="dy" :class="{ on: d.day === day, mine: d.sessions.some(mine) }" :disabled="!d.sessions.length" :aria-pressed="d.day === day" data-testid="sc-day" :data-day="d.day" @click="tapped = d.day">
        <b data-fit>{{ dayName(d.day, today, true) }}</b><span data-fit>{{ d.sessions.length ? t('cl.c.n', { n: d.sessions.length }) : t('cl.c.no') }}</span></button>
      <button type="button" class="wk" data-testid="sc-next" @click="from = addDays(data.from, 7)">{{ t('cl.c.next_week') }} ›</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="sc-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="sc-note">{{ note }}</div>
    <div class="list">
      <div v-for="c in shown" :key="c.id" class="cls" :class="{ off: c.cancelled }" data-testid="sc-class" :data-name="c.name">
        <div class="tm"><b>{{ timeText(c, tz).split('–')[0] }}</b><small>{{ timeText(c, tz).split('–')[1] }}</small></div>
        <div class="grow"><b>{{ pick(c.name, c.name_en) }}</b>
          <small>{{ [c.staff_name, c.room_name, m(c.price)].filter(Boolean).join(' · ') }}</small>
          <small v-if="c.cancelled" class="red">{{ t('cl.c.cancelled') }}</small>
          <small v-else-if="mine(c)" class="my" data-testid="sc-mine" :data-status="mine(c)!.status">
            {{ mine(c)!.status === 'waitlist' ? t('cl.c.wait_pos', { n: mine(c)!.wait_pos ?? 1 }) : seatText(mine(c)!.status) }}
            <router-link v-if="mine(c)!.order_token" :to="'/o/' + mine(c)!.order_token">{{ mine(c)!.public_no }} ›</router-link></small>
          <small v-else-if="c.mine?.status === 'wait_expired'">{{ seatText('wait_expired') }}</small>
          <small v-else-if="c.left > 0" :class="c.left <= FEW ? 'red' : 'left'" data-testid="sc-left">{{ t('cl.c.left', { n: c.left }) }}</small>
          <small v-else class="full">{{ c.wait_open ? t('cl.c.full_wait', { n: c.waiting }) : t('cl.c.full') }}</small>
        </div>
        <template v-if="c.cancelled" />
        <button v-else-if="mine(c) && mine(c)!.status !== 'attended' && !started(c)" type="button" class="go" :disabled="busy === c.id" data-testid="sc-give-up" @click="giveUp(c)">
          {{ mine(c)!.status === 'waitlist' ? t('cl.c.unwait') : t('cl.c.give_up') }}</button>
        <template v-else-if="mine(c)" />
        <button v-else-if="c.left > 0" type="button" class="go main" data-help="cl-book" :disabled="!canBook || busy === c.id" data-testid="sc-book" @click="book(c)">{{ t('cl.c.book') }}</button>
        <button v-else-if="c.wait_open" type="button" class="go" :disabled="!canBook || busy === c.id" data-testid="sc-wait" @click="book(c, true)">{{ t('cl.c.wait') }}</button>
      </div>
    </div>
    <p v-if="!data.sessions.length" class="none">{{ t('cl.c.none') }}</p>
    <p v-if="rules" class="rule">{{ t('cl.c.rule', { late: hours(rules.late_min) }) }}<template v-if="rules.deduct"> {{ t('cl.c.rule_deduct') }}</template></p>
  </section>
</template>

<style scoped>
.strip { display: flex; gap: 7px; overflow-x: auto; margin: 0 -14px 10px; padding: 1px 14px 2px; scrollbar-width: none; }
.strip::-webkit-scrollbar { display: none; }
.strip button { position: relative; flex: none; min-width: 70px; min-height: 47px; border: 1px solid #e3d3bb; background: #fffdf9; border-radius: 10px; padding: 4px 8px; font: inherit; color: var(--ink); cursor: pointer; display: grid; justify-items: center; align-content: center; gap: 1px; }
.dy b { font-size: 13.5px; } .dy span { font-size: 12px; white-space: nowrap; } .strip .wk { font-size: 13px; color: var(--brand); font-weight: 600; white-space: nowrap; }
.dy.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); background: #fff4f2; color: var(--brand); } .dy:disabled { opacity: .5; cursor: default; }
.dy.mine::after { content: ''; position: absolute; top: 5px; inset-inline-end: 6px; width: 6px; height: 6px; border-radius: 50%; background: #1f7a3f; }
.list { display: grid; grid-template-columns: minmax(0, 1fr); gap: 9px; }
.cls { display: flex; align-items: center; gap: 12px; min-width: 0; border: 1px solid #efe3d1; background: #fffdf9; border-radius: 14px; padding: 11px 12px; } .cls.off { opacity: .6; }
.tm { display: grid; text-align: center; min-width: 50px; } .tm b { font-size: 17px; } .tm small { color: var(--muted); font-size: 12.5px; }
.grow { display: grid; gap: 2px; min-width: 0; flex: 1; } .grow b { font-size: 15.5px; overflow-wrap: anywhere; } .grow small { font-size: 12.5px; color: var(--muted); }
.grow .left { color: #1f7a3f; font-weight: 600; } .grow .my { color: var(--brand); font-weight: 600; } .grow .full { color: #8a5a10; font-weight: 600; }
.grow .red { color: #b42318; font-weight: 600; }
.go { flex: none; border: 1.3px solid var(--brand); background: #fff; color: var(--brand); border-radius: 999px; padding: 5px 16px; font: inherit; font-size: 13.5px; line-height: 20px; font-weight: 600; cursor: pointer; }
.go.main { background: var(--brand); color: #fff; } .go:disabled { opacity: .5; cursor: default; }
.none, .rule { margin: 10px 0 0; font-size: 12.5px; color: var(--muted); }
@media (min-width: 768px) { .strip { margin: 0 0 12px; padding: 1px; flex-wrap: wrap; } .list { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; } }
</style>
