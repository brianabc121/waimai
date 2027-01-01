<script setup lang="ts">
// 竞价推广 → 概况 (docs/MALL_ADS_DESIGN.md §10, mockup 03): what the ads
// credit holds, what today cost against the budgets, the clicks and views,
// a row a delivery brand with its campaign, and what needs looking at
// (TG42: the credit cannot pay one more click, or holds less than three
// days of the budgets; the platform paused a campaign; a rating below 3.5).
// Every amount is the server's; the page only adds the brands' together
// and says how many days the credit lasts. Turning a campaign off is for
// those who see the bills (TG14), starting and changing it the owner's.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../api'
import { money, t } from '../i18n'
import { latest } from '../retry'
import { type TgBrandPlan, type TgPlan, type TgPlansPage, tgCan, tgError, tgLeast } from '../tg'
import { tgChannelPlace } from '../tgChannel'
import { dayOf } from './staff/time'
import { useTgWhere } from '../tgWhere'
import { hqOfStore, openHQ } from '../session'

const emit = defineEmits<{ (e: 'go', tab: string, brand?: number): void }>()
const where = useTgWhere()
const base = where.base
const page = ref<TgPlansPage | null>(null)
const error = ref(''), busy = ref(false)
const reads = latest()
async function load() {
  const fresh = reads.next()
  error.value = ''
  try {
    const p = await get<TgPlansPage>(`${base}/plans`)
    if (fresh()) page.value = p
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
onMounted(load)

const cur = computed(() => page.value?.currency ?? '')
const m = (v: number) => money(v, cur.value)
const owner = computed(() => where.owner)
// a store's chain row: into the head office, for those who read its bills there
const office = computed(() => {
  const h = where.hq ? null : hqOfStore()
  return h?.perms.includes('hq.finance') ? h : null
})
const available = computed(() => page.value?.available ?? 0)
// the store's plans, those of the plaza's channels too, for they spend the
// same credit; not one from before its brand went up to the head office,
// which shows no more (review bea0966 F25b-1, F25b-3)
const plans = computed(() => [...(page.value?.brands ?? []).flatMap(b => b.plan && !b.chain ? [b.plan] : []), ...(page.value?.channels ?? [])])
const running = computed(() => plans.value.filter(p => p.active && !p.paused))
const budgets = computed(() => running.value.reduce((s, p) => s + p.daily_budget, 0))
const spent = computed(() => plans.value.reduce((s, p) => s + p.spent, 0))
const paid = computed(() => plans.value.reduce((s, p) => s + p.paid, 0))
const clicks = computed(() => plans.value.reduce((s, p) => s + p.clicks, 0))
const shows = computed(() => plans.value.reduce((s, p) => s + p.shows, 0))
// how long the credit lasts, and whether it pays one more click: by every
// plan of the merchant that spends it, as the platform's message says it
const daily = computed(() => page.value?.budgets ?? 0)
const days = computed(() => daily.value > 0 ? Math.floor(Math.max(available.value, 0) / daily.value) : null)
const pct = (a: number, b: number) => b > 0 ? Math.min(100, Math.round(a / b * 100)) : 0
const rate = (c: number, s: number) => s > 0 ? `${(c / s * 100).toFixed(1)}%` : '—'

type State = 'none' | 'chain' | 'off' | 'paused' | 'blocked' | 'refunding' | 'country_off' | 'low_rating' | 'low_bid' | 'words' | 'stopped' | 'short' | 'on'
function state(b: TgBrandPlan): State {
  const p = b.plan
  // an outlet of a head office brand: the head office's plan (§18.7), even
  // when the store's own from before its brand went up is still there
  if (b.chain) return 'chain'
  if (!p) return 'none'
  if (!p.active) return 'off'
  if (p.paused) return 'paused'
  if (page.value?.blocked) return 'blocked'
  if (page.value?.refunding) return 'refunding'
  if (!page.value?.on) return 'country_off'
  if (b.e === 0) return 'low_rating'
  // no bid of it can win a place: all below their floors, which rose since, or words nobody has looked at yet
  const can = page.value ? tgCan(p, page.value.floors) : null
  if (can?.waiting) return 'words'
  if (can && !can.any) return 'low_bid'
  if (p.stopped) return 'stopped'
  if (available.value < tgLeast(p)) return 'short'
  return 'on'
}
const hours = (h: string[][]) => h.length ? h.map(x => x.join('–')).join(' ') : t('tg.pl.all_hours')

// a bid below its floor shows nothing at its place, whatever the others do
function lows(p: TgPlan, name: string): { text: string; kind: string }[] {
  const f = page.value?.floors
  if (!f) return []
  const seen = new Set<string>()
  return tgCan(p, f).low.filter(x => !seen.has(x.kind) && !!seen.add(x.kind)).map(x => ({
    text: t('tg.n.low_bid', { b: name, p: x.kind === 'nearby' || x.kind === 'services' || x.kind === 'search' ? t('tg.pl.' + x.kind) : tgChannelPlace(x.kind), v: m(x.bid), f: m(x.floor) }), kind: 'warn' }))
}
const notes = computed(() => {
  const p = page.value
  if (!p) return []
  const out: { text: string; kind: string }[] = []
  // kept off by the platform (TG52): why and until when, never who
  if (p.blocked) out.push({ text: p.blocked.until ? t('tg.n.blocked_until', { d: dayOf(p.blocked.until, p.timezone), s: p.blocked.note }) : t('tg.n.blocked', { s: p.blocked.note }), kind: 'bad' })
  if (p.refunding) out.push({ text: t('tg.n.refunding'), kind: 'bad' })
  if (!Object.values(p.floors).some(Boolean)) out.push({ text: t('tg.n.not_here'), kind: 'warn' })
  else if (!p.on) out.push({ text: t('tg.n.country_off'), kind: 'warn' })
  if (daily.value > 0 && available.value < p.least) out.push({ text: t('tg.n.short', { v: m(Math.max(available.value, 0)) }), kind: 'bad' })
  else if (daily.value > 0 && available.value < 3 * daily.value) out.push({ text: t('tg.n.low', { v: m(available.value), b: m(daily.value) }), kind: 'warn' })
  for (const b of p.brands) {
    const x = b.plan
    if (!x || !x.active || b.chain) continue
    if (x.paused) out.push({ text: t('tg.n.paused', { b: b.brand_name, s: x.pause_note }), kind: 'bad' })
    else if (b.e === 0) out.push({ text: t('tg.n.low_rating', { b: b.brand_name }), kind: 'warn' })
    else if (x.stopped) out.push({ text: t('tg.n.stopped', { b: b.brand_name }), kind: 'info' })
    if (!x.paused) {
      if (tgCan(x, p.floors).waiting) out.push({ text: t('tg.n.words', { b: b.brand_name }), kind: 'warn' })
      out.push(...lows(x, b.brand_name))
    }
  }
  for (const x of p.channels ?? []) {
    if (!x.active) continue
    const b = `${x.brand_name} · ${t('tg.ch.' + x.channel)}`
    if (x.paused) out.push({ text: t('tg.n.paused', { b, s: x.pause_note }), kind: 'bad' })
    else if (x.stopped) out.push({ text: t('tg.n.stopped', { b }), kind: 'info' })
    if (!x.paused) out.push(...lows(x, x.brand_name))
  }
  if (p.coming) out.push({ text: t('tg.n.coming', { d: dayOf(p.coming.starts_at, p.timezone), f: m(p.coming.floor), m: m(p.coming.min_daily) }), kind: 'info' })
  return out
})

async function stop(b: TgBrandPlan) {
  if (busy.value || !confirm(t('tg.o.stop_ask', { b: b.brand_name }))) return
  busy.value = true; error.value = ''
  try { page.value = await post<TgPlansPage>(`${base}/plans/${b.brand_id}/stop`) } catch (e) { error.value = tgError(e); await load() } finally { busy.value = false }
}
</script>

<template>
  <div class="stack" data-testid="tg-overview">
    <div v-if="error" class="banner bad" data-testid="tg-o-error">{{ error }}</div>
    <template v-if="page">
      <div class="cards">
        <div class="ox-panel card cash">
          <span class="l">{{ t('tg.available') }}</span>
          <b class="v" data-testid="tg-o-available">{{ m(available) }}</b>
          <div class="row between s"><span v-if="days != null">{{ t('tg.o.days', { v: m(daily), n: days }) }}</span><span v-else></span>
            <button class="btn small" data-testid="tg-o-topup" @click="emit('go', 'wallet')">{{ t('tg.o.top_up') }}</button></div>
        </div>
        <div class="ox-panel card">
          <span class="l">{{ t('tg.o.today') }}</span>
          <b class="v" data-testid="tg-o-spent">{{ m(spent) }} <small>/ {{ m(budgets) }}</small></b>
          <div class="bar"><i :style="{ width: pct(spent, budgets) + '%' }"></i></div>
        </div>
        <div class="ox-panel card">
          <span class="l">{{ t('tg.o.paid') }}</span>
          <b class="v" data-testid="tg-o-paid">{{ paid }}</b>
          <span class="s">{{ t('tg.o.free', { n: clicks - paid, s: page.some ? '—' : shows }) }}</span>
        </div>
        <div class="ox-panel card">
          <span class="l">{{ t('tg.o.avg') }}</span>
          <b class="v">{{ paid ? m(Math.round(spent / paid)) : '—' }}</b>
          <span class="s">{{ t('tg.o.rate', { v: page.some ? '—' : rate(clicks, shows) }) }}</span>
        </div>
      </div>

      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('tg.t.plan') }} <small class="muted">{{ t('tg.o.plans_hint') }}</small></h2></div>
        <div class="ox-scroll">
          <table class="data" data-testid="tg-o-plans">
            <thead><tr><th>{{ t('tg.o.c.brand') }}</th><th>{{ t('tg.o.c.where') }}</th><th class="r">{{ t('tg.o.c.today') }}</th><th class="r">{{ t('tg.o.c.shows') }}</th>
              <th class="r">{{ t('tg.o.paid') }}</th><th class="r">{{ t('tg.o.c.avg') }}</th><th>{{ t('tg.o.c.hours') }}</th><th>{{ t('tg.o.c.state') }}</th><th></th></tr></thead>
            <tbody>
              <tr v-for="b in page.brands" :key="b.brand_id" data-testid="tg-o-plan" :data-brand="b.brand_id" :data-state="state(b)">
                <td><b>{{ b.brand_name }}</b><div class="small muted">{{ b.rating_made ? t('tg.o.rating_made') : t('tg.o.rating', { v: b.rating?.toFixed(1) ?? '—' }) }}<template v-if="b.outlets"> · {{ t('tg.o.outlets', { n: b.outlets }) }}</template></div></td>
                <template v-if="b.plan && !b.chain">
                  <td><span v-if="b.plan.nearby_bid" class="where">{{ t('tg.o.nearby_bid', { v: m(b.plan.nearby_bid) }) }}</span>
                    <span v-if="b.plan.words?.length" class="where">{{ t('tg.o.words', { n: b.plan.words.length }) }}</span>
                    <span v-if="b.plan.services_bid" class="where">{{ t('tg.o.services_bid', { v: m(b.plan.services_bid) }) }}</span></td>
                  <td class="r">{{ m(b.plan.spent) }} / {{ m(b.plan.daily_budget) }}<div class="bar"><i :style="{ width: pct(b.plan.spent, b.plan.daily_budget) + '%' }"></i></div></td>
                  <td class="r">{{ page.some ? '—' : b.plan.shows }}</td>
                  <td class="r">{{ b.plan.paid }}</td>
                  <td class="r">{{ b.plan.paid ? m(Math.round(b.plan.spent / b.plan.paid)) : '—' }}</td>
                  <td class="small">{{ hours(b.plan.hours) }}</td>
                </template>
                <td v-else colspan="6" class="muted small" :data-testid="b.chain ? 'tg-o-chain' : undefined">{{ b.chain ? t('tg.o.chain') : '' }}
                  <a v-if="b.chain && office" href="#" data-testid="tg-o-to-hq" @click.prevent="openHQ(office.merchant_id, '/hq/tg')">{{ t('tg.o.to_hq') }}</a></td>
                <td><span class="tag" :class="{ ok: state(b) === 'on', warn: ['stopped', 'short', 'country_off', 'low_rating', 'low_bid', 'words'].includes(state(b)), bad: ['paused', 'blocked', 'refunding'].includes(state(b)) }">{{ t('tg.s.' + state(b)) }}</span></td>
                <td class="r nowrap">
                  <template v-if="!b.chain">
                    <button v-if="owner" class="btn small" data-testid="tg-o-edit" @click="emit('go', 'plan', b.brand_id)">{{ b.plan ? t('tg.o.edit') : t('tg.o.new') }}</button>
                    <button v-if="b.plan?.active" class="btn small" :disabled="busy" data-testid="tg-o-stop" @click="stop(b)">{{ t('tg.o.stop') }}</button>
                  </template>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('tg.o.notes') }}</h2></div>
        <div class="stack notes" data-testid="tg-o-notes">
          <div v-for="(n, i) in notes" :key="i" class="note" :class="n.kind" data-testid="tg-o-note">{{ n.text }}</div>
          <p v-if="!notes.length" class="muted small" style="margin:0">{{ t('tg.n.none') }}</p>
        </div>
      </div>
      <p class="rules">{{ t('tg.o.hint') }}</p>
    </template>
  </div>
</template>

<style scoped>
.where { display: block; white-space: nowrap; }
.cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 12px; }
.card { display: grid; gap: 4px; align-content: start; }
.card .l { color: var(--muted); font-size: 13px; }
.card .v { font-size: 26px; font-variant-numeric: tabular-nums; line-height: 1.25; }
.card .v small { font-size: 13px; color: var(--muted); font-weight: 500; }
.card .s, .s { color: var(--muted); font-size: 12.5px; }
.card.cash { border-color: #e7b9a4; background: #fff7f1; } .card.cash .v { color: #8a1f17; }
.bar { height: 6px; border-radius: 3px; background: #efe5d6; overflow: hidden; margin-top: 4px; min-width: 90px; }
.bar i { display: block; height: 100%; background: #e07b39; border-radius: 3px; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; }
td .btn + .btn { margin-inline-start: 6px; }
.notes .note { border-radius: 10px; padding: 9px 12px; font-size: 13.5px; line-height: 1.5; }
.note.bad { background: #fdecea; color: #8a1f17; } .note.warn { background: #fff4d6; color: #6b4a00; } .note.info { background: #f1ece4; color: #4a3428; }
.rules { margin: 0; font-size: 13px; color: #2f4f6f; background: #eef4fb; border: 1px solid #c9dbef; border-radius: 10px; padding: 10px 12px; line-height: 1.6; }
</style>
