<script setup lang="ts">
// The store's timetable on its page (课表, docs/SERVICE_DESIGN.md §5.11,
// effect picture 07): the coming days' classes guests can book, with the
// seats left. Booking a seat makes its service order at once (paid at the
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
import { addDays, dayLabel } from '../../service'
import { byDay, classErr, hours, seatText, timeText, type ClassSession, type SeatResult, type StoreClasses } from '../../classes'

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
const days = computed(() => byDay(data.value?.sessions ?? [], tz.value))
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
  <section v-if="data && (data.sessions.length || from)" class="sc" data-testid="store-classes">
    <div class="hd"><h3>{{ t('cl.c.title') }}</h3>
      <span class="nav">
        <button v-if="from" class="btn small" @click="from = ''">‹ {{ t('cl.c.this_week') }}</button>
        <button class="btn small" data-testid="sc-next" @click="from = addDays(data.from, 7)">{{ t('cl.c.next_week') }} ›</button>
      </span></div>
    <p v-if="rules" class="muted small rule">{{ t('cl.c.rule', { late: hours(rules.late_min) }) }}<template v-if="rules.deduct"> {{ t('cl.c.rule_deduct') }}</template></p>
    <div v-if="error" class="banner bad" data-testid="sc-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="sc-note">{{ note }}</div>
    <div v-for="d in days" :key="d.day" class="day">
      <b class="dl">{{ dayLabel(d.day) }}</b>
      <div v-for="c in d.sessions" :key="c.id" class="cls" :class="{ off: c.cancelled }" data-testid="sc-class" :data-name="c.name">
        <div class="tm"><b>{{ timeText(c, tz).split('–')[0] }}</b><small>{{ timeText(c, tz).split('–')[1] }}</small></div>
        <div class="grow"><b>{{ pick(c.name, c.name_en) }}</b>
          <small>{{ [c.staff_name, c.room_name].filter(Boolean).join(' · ') }} · {{ m(c.price) }}</small>
          <small v-if="c.cancelled" class="red">{{ t('cl.c.cancelled') }}</small>
          <small v-else-if="mine(c)" class="mine" data-testid="sc-mine" :data-status="mine(c)!.status">
            {{ mine(c)!.status === 'waitlist' ? t('cl.c.wait_pos', { n: mine(c)!.wait_pos ?? 1 }) : seatText(mine(c)!.status) }}
            <router-link v-if="mine(c)!.order_token" :to="'/o/' + mine(c)!.order_token">{{ mine(c)!.public_no }} ›</router-link></small>
          <small v-else-if="c.mine?.status === 'wait_expired'" class="muted">{{ seatText('wait_expired') }}</small>
          <small v-else-if="c.left > 0" class="left">{{ t('cl.c.left', { n: c.left }) }}</small>
          <small v-else class="red">{{ c.wait_open ? t('cl.c.full_wait', { n: c.waiting }) : t('cl.c.full') }}</small>
        </div>
        <div class="act">
          <template v-if="c.cancelled" />
          <button v-else-if="mine(c) && mine(c)!.status !== 'attended' && !started(c)" class="btn small" :disabled="busy === c.id" data-testid="sc-give-up" @click="giveUp(c)">
            {{ mine(c)!.status === 'waitlist' ? t('cl.c.unwait') : t('cl.c.give_up') }}</button>
          <template v-else-if="mine(c)" />
          <button v-else-if="c.left > 0" class="btn small primary" :disabled="!canBook || busy === c.id" data-testid="sc-book" @click="book(c)">{{ t('cl.c.book') }}</button>
          <button v-else-if="c.wait_open" class="btn small" :disabled="!canBook || busy === c.id" data-testid="sc-wait" @click="book(c, true)">{{ t('cl.c.wait') }}</button>
        </div>
      </div>
    </div>
    <p v-if="!data.sessions.length" class="muted small">{{ t('cl.c.none') }}</p>
  </section>
</template>

<style scoped>
.sc { margin-top: 8px; }
.hd { display: flex; justify-content: space-between; align-items: center; }
.hd h3 { font-size: 15px; margin: 12px 0 4px; }
.nav { display: flex; gap: 6px; }
.rule { margin: 0 0 6px; }
.day { margin-bottom: 8px; }
.dl { display: block; font-size: 13px; color: var(--brand); margin: 8px 0 4px; }
.cls { display: flex; align-items: center; gap: 10px; border: 1px solid var(--line); background: var(--paper, #fff); border-radius: 12px; padding: 10px 12px; margin-bottom: 6px; }
.cls.off { opacity: .6; }
.tm { display: grid; text-align: center; min-width: 46px; }
.tm small { color: var(--muted); font-size: 11px; }
.grow { display: grid; gap: 2px; min-width: 0; flex: 1; }
.grow small { font-size: 12px; color: var(--muted); }
.grow .left { color: #1f7a3f; }
.grow .mine { color: var(--brand); font-weight: 600; }
.red { color: #b42318 !important; }
.act { flex: none; }
</style>
