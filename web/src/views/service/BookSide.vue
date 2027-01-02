<script setup lang="ts">
// The panel beside the services of a store, on a computer
// (docs/SERVICE_STORE_STYLE_DESIGN.md FD18): what was picked, who does it,
// which day and time, what it comes to (the server's sum, offers taken off),
// and on to confirming. One more guest, a room, the address of a home visit
// are for the booking page.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { money, t } from '../../i18n'
import { atZone, canServe, hm, lineName, listPrice, todayIn, type BookingSoon, type PublicStaff, type StoreBooking } from '../../service'
import { tryToken } from '../../tryMode'
import type { Item, Storefront } from '../../types'
import HomeWhere from './HomeWhere.vue'
import SoonDays from './SoonDays.vue'
import WhenPick from './WhenPick.vue'
import WhoStrip from './WhoStrip.vue'
import { daysAhead, usePrice, useTimes } from './bookForm'
import { cardName, lengthGroup, type BookPick } from './svcLook'
import { dayName, extraOf, isTable, lenText, minsOf, priceText, sumText, timesText } from './svcWords'

const props = defineProps<{ store: Storefront; slug: string; info: StoreBooking | null; soon: BookingSoon | null; pick: BookPick; canBook: boolean }>()
const emit = defineEmits<{ go: [more?: boolean] }>()
const byId = computed(() => new Map(props.store.categories.flatMap(c => c.items).map(i => [i.id, i])))
const cur = computed(() => props.store.branch.currency), tz = computed(() => props.store.branch.timezone), today = computed(() => todayIn(tz.value))
const rows = computed(() => props.pick.lines.filter(l => byId.value.has(l.item_id)).map(l => ({ l, it: byId.value.get(l.item_id)! })))
const home = computed(() => !!props.info && !props.info.settings.visit)
// (the first free times are the services'; with classes too, their timetable says the days)
const classes = computed(() => [...byId.value.values()].some(i => i.service?.book_shape === 'class'))
const word = computed(() => props.info?.staff_word || t('bk.staff_word'))
/* eslint-disable vue/no-mutating-props -- the pick is shared by the blocks of the page */
const pk = props.pick
// the choices made, but for the length, which is said already
const chosen = (it: Item, ids: number[]) => it.groups.filter(g => g.id !== lengthGroup(it)?.id).flatMap(g => g.options).filter(o => ids.includes(o.id)).map(o => lineName(o)).join(' · ')
function drop(id: number) { pk.lines = pk.lines.filter(l => l.item_id !== id) }

// ---- who: those who do every one of them first, then those who do some ----
const serves = (it: Item, id: number) => (it.service?.staff_need ?? 1) > 0 && canServe(it, id)
const people = computed(() => {
  const l = (props.info?.staff ?? []).filter(p => !home.value || p.home_ok), all = (p: PublicStaff) => rows.value.every(r => !r.it.service?.staff_need || serves(r.it, p.id))
  const some = l.filter(p => rows.value.some(r => serves(r.it, p.id)))
  return [...some.filter(all), ...some.filter(p => !all(p))]
})
// the one picked before no longer does any of what is picked now
watch(people, l => { if (rows.value.length && props.info && pk.staff && !l.some(p => p.id === pk.staff)) pk.staff = 0 })
const person = computed(() => people.value.find(p => p.id === pk.staff))
const priceOf = (p: PublicStaff | null) => rows.value.reduce((n, r) => n + (p && serves(r.it, p.id) ? listPrice(r.it, p.level_id ?? -1) : r.it.price) + extraOf(r.it, r.l.option_ids), 0)
const same = computed(() => people.value.every(p => priceOf(p) === priceOf(null)))
const notBy = computed(() => person.value ? rows.value.find(r => r.it.service?.staff_need && !serves(r.it, person.value!.id))?.it : undefined)
const fee = computed(() => props.info?.settings.chosen_fee ?? 0)

// ---- when, and what it comes to ----
const lines = computed(() => rows.value.map(r => ({ guest: 1, item_id: r.l.item_id, option_ids: r.l.option_ids, staff_id: pk.staff && serves(r.it, pk.staff) ? pk.staff : 0 })))
const times = useTimes(() => props.slug, () => rows.value.length && props.info ? { lines: lines.value, where: home.value ? 'home' : 'visit', tz: tz.value, days: daysAhead(props.info.settings.ahead_days) } : null, pk)
const { days, people: nexts, loading, gone, first, settled } = times
// (a home visit's price needs the address: theirs chosen above, or on the booking page)
const { estimate, error } = usePrice(() => props.slug, () => settled.value && pk.time && (!home.value || pk.addr)
  ? { start: atZone(pk.day, pk.time, tz.value), lines: lines.value, ...(home.value ? { where: 'home', address_id: pk.addr } : {}), try: tryToken(props.slug) || undefined } : null, () => home.value)
const offs = computed(() => { const e = estimate.value; return !e ? [] : [...e.dish_discounts.map(d => ({ name: lineName(d), v: d.amount })),
  ...(e.totals.discount ? [{ name: e.totals.promotion_name ? lineName({ name: e.totals.promotion_name, name_en: e.totals.promotion_name_en ?? '' }) : t('bk.c.offer'), v: e.totals.discount }] : [])] })
const fees = computed(() => estimate.value?.lines.filter(l => l.kind === 'fee') ?? [])
const mins = computed(() => rows.value.reduce((n, r) => n + minsOf(r.it, r.l.option_ids), 0))

// how tall the panel is, for the template to keep its foot in sight (--hm-side, docs/STORE_THEME_API.md)
const panel = ref<HTMLElement | null>(null)
let sees: ResizeObserver | null = null
onMounted(() => {
  sees = new ResizeObserver(() => document.documentElement.style.setProperty('--hm-side', `${panel.value?.offsetHeight ?? 0}px`))
  if (panel.value) sees.observe(panel.value)
})
onBeforeUnmount(() => { sees?.disconnect(); document.documentElement.style.removeProperty('--hm-side') })

// the button always answers: what is still missing is said, and shown
const nudge = ref(false), box = ref<HTMLElement | null>(null)
const need = computed(() => !rows.value.length ? t('bk.p.need_item') : !pk.time ? t('bk.p.need_time') : '')
watch(need, x => { if (!x) nudge.value = false })
function go() {
  if (!need.value) { emit('go'); return }
  nudge.value = true
  if (rows.value.length) box.value?.scrollIntoView({ block: 'center', behavior: 'smooth' })
}
</script>

<template>
  <section ref="panel" class="side" data-testid="book-side">
    <h3>{{ t('bk.c.title') }}</h3>
    <HomeWhere v-if="home" :store="store" :slug="slug" :info="info" :soon="soon" :pick="pick" side class="where" />
    <p v-if="!rows.length" class="muted" :class="{ ask: nudge }">{{ t('bk.s.side_empty') }}</p>
    <div v-for="r in rows" :key="r.it.id" class="ln" data-testid="book-side-line">
      <span class="grow"><b>{{ cardName(lineName(r.it), minsOf(r.it)) }}</b><small>{{ lenText(minsOf(r.it, r.l.option_ids)) }}<template v-if="chosen(r.it, r.l.option_ids)"> · {{ chosen(r.it, r.l.option_ids) }}</template></small></span>
      <span class="pr">{{ priceText(r.it, cur, r.l.option_ids) }}</span>
      <button type="button" class="x" :aria-label="t('bk.s.drop')" @click="drop(r.it.id)">✕</button></div>
    <SoonDays v-if="!rows.length && !classes" :slug="slug" :soon="soon" :info="info" :timezone="tz" :pick="pick" grid class="part" />
    <template v-if="rows.length">
      <button v-if="!rows.every(r => isTable(r.it))" type="button" class="more" :disabled="!canBook" data-testid="book-side-more" @click="emit('go', true)">{{ t('bk.add_guest') }}</button>
      <div v-if="people.length" class="part">
        <h4>{{ word }}<small v-if="same && !fee">{{ t('bk.p.same') }}</small></h4>
        <WhoStrip grid :people="people" :on="pk.staff" :next="id => nexts.get('1.' + id)" :today="today" :currency="cur" :price="same ? undefined : priceOf" @pick="pk.staff = $event" />
        <p v-if="notBy && person" class="muted hint">{{ t('bk.s.not_by', { item: lineName(notBy), name: person.name }) }}</p>
        <p v-if="fee" class="muted hint">{{ t('bk.c.chosen_fee', { fee: money(fee, cur) }) }}</p>
      </div>
      <div ref="box" class="part" :class="{ nudge: nudge && !pk.time }" data-help="svc-time">
        <h4>{{ t('bk.c.pick_time') }}<small v-if="person">{{ t('bk.p.of', { name: person.name }) }}</small></h4>
        <p v-if="gone" class="ask" data-testid="book-gone">{{ t('bk.p.gone', { time: gone }) }}</p>
        <WhenPick grid :days="days" :day="pk.day" :time="pk.time" :today="today" :loading="loading || !info" :first="first" @day="d => { if (d !== pk.day) { pk.day = d; pk.time = '' } }" @time="pk.time = $event" />
      </div>
    </template>
    <div class="ft">
      <p v-if="times.error.value || error" class="ask" data-testid="book-side-error">{{ times.error.value || error }}</p>
      <template v-if="rows.length">
        <div class="tot"><span class="grow"><template v-if="estimate">{{ dayName(pk.day, today) }} {{ hm(estimate.start, tz) }}–{{ hm(estimate.end, tz) }}</template><template v-else>{{ t('bk.estimate') }} · {{ lenText(mins) }}</template></span>
          <b data-testid="book-side-total">{{ estimate ? money(estimate.totals.total, cur) : sumText(priceOf(person ?? null), rows.map(r => r.it), cur) }}</b></div>
        <p v-for="(f, i) in fees" :key="'f' + i" class="sm"><span class="grow">{{ lineName(f) }}{{ timesText(f) }}</span>{{ money(f.line_total, cur) }}</p>
        <p v-if="estimate?.home" class="sm" data-testid="book-side-fee"><span class="grow">{{ t('hv.fee') }}</span>{{ money(estimate.totals.delivery_fee, cur) }}</p>
        <p v-for="(o, i) in offs" :key="'o' + i" class="sm gold"><span class="grow">{{ o.name }}</span>−{{ money(o.v, cur) }}</p>
        <p class="muted">{{ home ? t(estimate ? 'hv.pay_after' : 'bk.p.home_fee') : estimate ? t('bk.c.pay_at_store') : t('bk.s.side_note') }}</p>
      </template>
      <p v-if="nudge && need" class="ask" role="alert" data-testid="book-side-need">{{ t('bk.p.need', { what: need }) }}</p>
      <button type="button" class="btn primary block big" :disabled="!canBook" data-testid="book-go" @click="go">{{ t('bk.p.go') }}</button>
    </div>
  </section>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; }
.side { background: var(--paper, #fff); border: 1px solid #efe3d1; border-radius: 14px; padding: 15px 16px 0; }
h3 { margin: 0 0 9px; font-size: 16px; } h4 { margin: 0 0 8px; font-size: 14px; } h4 small { margin-inline-start: 8px; font-weight: 400; font-size: 12.5px; color: var(--muted); }
.muted { margin: 0; font-size: 12.5px; } .hint { margin-top: 7px; }
.ln { display: flex; align-items: center; gap: 8px; border: 1px solid #efe3d1; background: #fffdf9; border-radius: 11px; padding: 8px 8px 8px 12px; margin-bottom: 7px; }
.ln b { font-size: 14px; overflow-wrap: anywhere; } .ln small { display: block; font-size: 12.5px; color: var(--muted); }
.pr { color: var(--red, var(--brand)); font-weight: 700; white-space: nowrap; }
.x { border: 0; background: none; color: var(--muted); width: 26px; height: 26px; cursor: pointer; font-size: 13px; }
.more { border: 0; background: none; padding: 2px 0; font: inherit; font-size: 13px; font-weight: 600; color: var(--brand); cursor: pointer; }
.where { margin-bottom: 14px; } .part { margin-top: 14px; } .nudge { margin-inline: -8px; padding: 8px; border-radius: 12px; background: #fff1ec; }
.ask { margin: 0 0 7px; font-size: 13px; color: var(--red, var(--brand)); font-weight: 600; }
.ft { position: sticky; bottom: 0; margin: 14px -16px 0; padding: 11px 16px 15px; border-top: 1px solid #efe3d1; border-radius: 0 0 14px 14px; background: var(--paper, #fff); }
.tot { display: flex; align-items: center; gap: 8px; font-size: 14px; font-weight: 600; } .tot b { font-size: 20px; color: var(--red, var(--brand)); white-space: nowrap; }
.sm { display: flex; gap: 8px; margin: 1px 0; font-size: 12.5px; color: var(--muted); } .sm.gold { color: #8a5a10; }
.ft .btn { margin-top: 10px; border-radius: 12px; }
@media (max-width: 1023.98px) { .side { display: none; } }
</style>
