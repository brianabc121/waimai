<script setup lang="ts">
// 推一推, /me/promote/boost?kind=market|house|yp|job&ref=… (docs/LISTING_ADS_DESIGN.md
// TG80, TG81, 效果图 04 ②): one listing of the person's. What people see
// (the usual card with “广告 ⓘ”), how complete it is and what would add
// points; if it cannot be promoted, why and where to fix it. Else the most
// a day, the days, the bid (the suggested one, or their own), the most it
// takes in all, the credit there is, and start. One on already: how it goes,
// change the most a day and the bid, or stop it.
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { refused, stableKey } from '../../retry'
import {
  boostLine, boostOffer, changeBoost, missText, startBoost, stopBoost, tbError, whyText,
  type BoostKind, type BoostOffer,
} from '../../tgBoost'
import '../../tgAd' // “广告 ⓘ”
import MePage from './MePage.vue'

const route = useRoute()
const kind = (['market', 'house', 'yp', 'job'].includes(String(route.query.kind)) ? route.query.kind : 'market') as BoostKind
const ref_ = String(route.query.ref ?? '')
const back = { market: '/me/listings', house: '/me/homes', yp: '/me/directory', job: '/me/hiring' }[kind]
const fixTo = { market: `/market/${ref_}/edit`, house: `/homes/${ref_}/edit`, yp: `/directory/${ref_}/edit`, job: `/me/hiring/${ref_}/edit` }[kind]
const offer = ref<BoostOffer | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
const f = reactive({ daily: 0, dailyOwn: false, dailyText: '', days: 3, bidOwn: false, bidText: '' })
const keys = stableKey()

const cur = computed(() => offer.value?.target.currency || 'PHP')
const m = (v: number) => money(v, cur.value)
const dailies = computed(() => {
  const least = offer.value?.min_daily ?? 2000
  return [...new Set([least, 5000, 10000].filter(v => v >= least))].sort((a, b) => a - b)
})
const daily = computed(() => f.dailyOwn ? toMinor(f.dailyText) : f.daily)
const bid = computed(() => f.bidOwn ? toMinor(f.bidText) : offer.value?.suggested ?? 0)
const on = computed(() => offer.value?.on)
const total = computed(() => daily.value * (on.value ? on.value.days : f.days))
const why = computed(() => offer.value?.target.why ?? [])

async function load() {
  error.value = ''
  try {
    const o = await boostOffer(kind, ref_)
    offer.value = o
    if (o.on) {
      f.daily = o.on.daily; f.dailyOwn = !dailies.value.includes(o.on.daily); f.dailyText = String(o.on.daily / 100)
      f.bidOwn = o.on.bid !== o.suggested; f.bidText = String(o.on.bid / 100)
    } else {
      f.daily = dailies.value[Math.min(1, dailies.value.length - 1)]
      f.days = o.days.includes(3) ? 3 : o.days[0]
      f.bidText = String(o.suggested / 100)
    }
  } catch (e) { error.value = tbError(e) }
}
onMounted(load)

function check(): boolean {
  const o = offer.value!
  if (!(daily.value > 0) || !(bid.value > 0)) { note.value = t('tb.e.money'); return false }
  if (daily.value < o.min_daily) { note.value = t('tb.e.daily_low', { v: m(o.min_daily) }); return false }
  if (bid.value < o.floor) { note.value = t('tb.e.bid_low', { v: m(o.floor) }); return false }
  if (bid.value > daily.value) { note.value = t('tb.e.bid_high'); return false }
  return true
}
async function act(go: () => Promise<unknown>, done: string) {
  if (busy.value) return
  busy.value = true; note.value = ''
  try { await go(); await load(); note.value = done } catch (e) {
    note.value = tbError(e)
    // the floor or the least a day went up while the page was open: show them
    // as they are now, so what they press next is what they read (review
    // 1184f67 F25a-8)
    if (e instanceof ApiError && (e.code === 'TG_BID_LOW' || e.code === 'TG_DAILY_LOW')) await again()
  } finally { busy.value = false }
}
// again reads the offer alone: what they typed or chose stays, but a choice
// that is no longer there
async function again() {
  try {
    const o = await boostOffer(kind, ref_)
    offer.value = o
    if (!f.dailyOwn && !dailies.value.includes(f.daily)) f.daily = dailies.value[0]
    if (!f.bidOwn) f.bidText = String(o.suggested / 100)
  } catch { /* what was refused is said already */ }
}
function start() {
  if (!check()) return
  // the bid that is on the page, the suggested one too: "at most {b} a
  // click" is what they agreed to (TG81)
  const body = { target_kind: kind, ref: offer.value!.target.ref, daily: daily.value, days: f.days, bid: bid.value }
  void act(async () => {
    try { await startBoost(body, keys.for(body)); keys.done() } catch (e) { if (refused(e)) keys.done(); throw e }
  }, t('tb.b.started'))
}
function save() { if (on.value && check()) void act(() => changeBoost(on.value!.id, daily.value, bid.value), t('tb.b.saved')) }
function stop() { if (on.value && confirm(t('tb.b.stop_ask'))) void act(() => stopBoost(on.value!.id), t('tb.b.stopped')) }
</script>

<template>
  <MePage :title="t('tb.b.title')" :back="back" layout="narrow">
    <div v-if="error" class="banner bad" data-testid="tb-b-error">{{ error }}</div>
    <div v-if="!offer && !error" class="muted">{{ t('loading') }}</div>
    <template v-else-if="offer">
      <div class="card pv" data-testid="tb-b-preview">
        <div class="pvh">{{ t('tb.b.preview') }} <small>{{ t('tb.b.preview_hint') }}</small></div>
        <div class="pvrow">
          <div class="ad"><span class="mark">{{ t('tg.ad.label') }}<i>i</i></span><b>{{ offer.target.title }}</b><small>{{ t('tb.ch.' + offer.target.channel) }}</small></div>
          <div v-if="offer.target.complete" class="cp" data-testid="tb-b-complete" :data-score="offer.target.complete.score">
            <b>{{ t('tb.b.complete', { n: offer.target.complete.score }) }}</b>
            <span class="bar"><i :style="{ width: Math.min(100, offer.target.complete.score) + '%' }" /></span>
            <small v-if="offer.target.complete.missing?.length">{{ missText(offer.target.complete.missing) }}</small>
            <small>{{ t('tb.b.complete_hint') }}</small>
          </div>
        </div>
      </div>

      <div v-if="why.length && !on" class="card no" data-testid="tb-b-why">
        <b>{{ t('tb.b.cannot') }}</b>
        <ul><li v-for="w in why" :key="w" :data-why="w">{{ whyText(w) }}</li></ul>
        <router-link :to="fixTo" class="btn small">{{ t('tb.b.fix') }}</router-link>
      </div>

      <template v-else>
        <div v-if="on" class="card now" data-testid="tb-b-on" :data-id="on.id">
          <b class="okc">✓ {{ boostLine(on) }}</b>
          <small class="muted">{{ t('tb.stats', { s: on.shows, c: on.clicks, v: m(on.spent) }) }}</small>
        </div>
        <div class="card form">
          <h3>{{ t('tb.b.daily') }}</h3>
          <div class="chips">
            <button v-for="v in dailies" :key="v" type="button" class="chip" :class="{ on: !f.dailyOwn && f.daily === v }" :data-daily="v" data-testid="tb-b-daily"
              @click="f.dailyOwn = false; f.daily = v">{{ m(v) }}</button>
            <button type="button" class="chip" :class="{ on: f.dailyOwn }" data-testid="tb-b-daily-own" @click="f.dailyOwn = true">{{ t('tb.b.own') }}</button>
          </div>
          <input v-if="f.dailyOwn" v-model="f.dailyText" inputmode="decimal" :placeholder="cur" data-testid="tb-b-daily-input" />
          <template v-if="!on">
            <h3>{{ t('tb.b.days') }}</h3>
            <div class="seg" role="radiogroup">
              <button v-for="d in offer.days" :key="d" type="button" :class="{ on: f.days === d }" :data-days="d" data-testid="tb-b-days" @click="f.days = d">{{ t('tb.b.day_n', { n: d }) }}</button>
            </div>
          </template>
        </div>
        <div class="card form">
          <h3 class="row2">{{ t('tb.b.bid') }}
            <button type="button" class="linkish" data-testid="tb-b-bid-own" @click="f.bidOwn = !f.bidOwn">{{ f.bidOwn ? t('tb.b.bid_suggest') : t('tb.b.bid_own') }} ›</button></h3>
          <input v-if="f.bidOwn" v-model="f.bidText" inputmode="decimal" :placeholder="cur" data-testid="tb-b-bid-input" />
          <b v-else class="sug" data-testid="tb-b-suggested">{{ t('tb.b.suggested', { v: m(offer.suggested) }) }}</b>
          <small class="muted">{{ t('tb.b.suggest_hint', { f: m(offer.floor) }) }}</small>
        </div>
        <p class="total" data-testid="tb-b-total">{{ t('tb.b.total', { t: m(total), d: m(daily), n: on ? on.days : f.days, b: m(bid) }) }}</p>
        <div class="avail">
          <span>{{ t('tb.b.avail') }} <b data-testid="tb-b-available">{{ m(offer.available) }}</b></span>
          <router-link :to="{ path: '/me/promote', query: { currency: cur } }" class="btn small" data-testid="tb-b-topup">{{ t('tb.topup') }}</router-link>
        </div>
        <small v-if="offer.available < daily" class="muted">{{ t('tb.b.short') }}</small>
        <small class="muted">{{ t('tb.b.count', { n: offer.count, m: offer.most }) }}</small>
        <div v-if="note" class="banner" role="status" data-testid="tb-b-note">{{ note }}</div>
        <div v-if="on" class="two">
          <button type="button" class="btn" :disabled="busy" data-testid="tb-b-stop" @click="stop">{{ t('tb.b.stop') }}</button>
          <button type="button" class="btn primary" :disabled="busy" data-testid="tb-b-save" @click="save">{{ t('tb.b.save') }}</button>
        </div>
        <button v-else type="button" class="btn primary block" :disabled="busy" data-testid="tb-b-start" @click="start">{{ t('tb.b.start') }}</button>
      </template>
    </template>
  </MePage>
</template>

<style scoped>
.pv { display: grid; gap: 10px; }
.pvh { font-size: 14px; font-weight: 600; }
.pvh small { color: var(--muted); font-weight: 400; font-size: 12px; margin-inline-start: 6px; }
.pvrow { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; align-items: start; }
.ad { display: grid; gap: 6px; border: 1px solid #ecdcc7; border-radius: 12px; padding: 10px; background: #fffdf8; }
.ad b { font-weight: 500; font-size: 14px; line-height: 1.4; overflow-wrap: anywhere; }
.ad small { color: var(--muted); font-size: 12px; }
.mark { justify-self: start; display: inline-flex; align-items: center; gap: 3px; font-size: 11.5px; font-weight: 600; padding: 0 4px 0 6px; border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; background: #fffaf3; }
.mark i { font-style: normal; font-size: 9.5px; width: 12px; height: 12px; line-height: 10px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
.cp { display: grid; gap: 6px; font-size: 13px; }
.cp b { font-size: 16px; font-weight: 600; }
.cp small { color: var(--muted); font-size: 12px; line-height: 1.5; }
.bar { height: 6px; border-radius: 3px; background: #eee3d4; overflow: hidden; }
.bar i { display: block; height: 100%; background: #2f6f73; }
.no { display: grid; gap: 8px; border: 1px solid #f1c6c0; }
.no ul { margin: 0; padding-inline-start: 20px; font-size: 14px; line-height: 1.7; color: #9b1c1c; }
.no .btn { justify-self: start; }
.now { display: grid; gap: 4px; }
.okc { color: #23784b; font-weight: 600; }
.form { display: grid; gap: 10px; }
h3 { margin: 0; font-size: 15px; font-weight: 600; }
.row2 { display: flex; justify-content: space-between; align-items: baseline; }
.linkish { border: 0; background: none; color: var(--muted); font: inherit; font-size: 13px; font-weight: 400; cursor: pointer; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chip { border: 1px solid var(--line); border-radius: 999px; padding: 6px 14px; background: var(--paper); cursor: pointer; font: inherit; font-size: 14px; color: var(--ink); }
.chip.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fbf1e6; font-weight: 600; }
.seg { display: grid; grid-template-columns: repeat(4, 1fr); border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
.seg button { border: 0; border-inline-start: 1px solid var(--line); background: var(--paper); padding: 8px 0; font: inherit; font-size: 14px; cursor: pointer; color: var(--ink); }
.seg button:first-child { border-inline-start: 0; }
.seg button.on { background: #fbf1e6; color: var(--red, #9b1c1c); font-weight: 600; box-shadow: inset 0 0 0 2px var(--red, #9b1c1c); }
.sug { font-size: 18px; font-weight: 600; }
.total { margin: 0; font-size: 13.5px; line-height: 1.6; color: #8a4b12; background: #fff4e3; border: 1px solid #f2d7a8; border-radius: 10px; padding: 10px 12px; }
.avail { display: flex; justify-content: space-between; align-items: center; gap: 10px; font-size: 14px; }
.avail b { font-size: 17px; }
.two { display: grid; grid-template-columns: 1fr 2fr; gap: 10px; }
@media (max-width: 380px) { .pvrow { grid-template-columns: 1fr; } }
</style>
