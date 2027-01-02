<script setup lang="ts">
// A forwarder's page as a customer looks it over, "先估价" (docs/PARCEL_DESIGN.md
// §23, effect pictures parcel-store-style 02 and 03): first what a parcel of
// the weight picked costs on each line and how long it takes (the server's
// reference prices, or its quote for a weight and size the customer types:
// the comparison's own function, with the volume weight beside the weight and
// the heavier marked: ParcelSizeCard), then four steps for a first timer, the
// rules as tiles that open, the pickup points and the reviews. A customer who
// has joined sees the mark and the warehouse address first, to copy.
// On a computer the store's page has two columns: the lines, the steps and
// the rules on the left; joining (or the address), the points and the
// reviews on the right, staying in view. The member's page shows it under
// "lines", without joining. The pages never work out a price.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { get } from '../../api'
import { money, t } from '../../i18n'
import { withTry } from '../../tryMode'
import { latest } from '../../retry'
import { wide } from '../../wide'
import { mapsKey } from '../../maps'
import { staticMap } from '../../locations'
import { cbm, days, departText, extraName, goodsText, kg, lineName, nextText, perText, refLabel, ruleName, statsText,
  type ParcelLine, type ParcelPoint, type ParcelStoreInfo, type StoreQuote, GOODS } from '../../parcel'
import { MAX_KG, MAX_SIDE, WEIGHTS, parseSize, pickRows, topLine } from './parcelPick'
import ParcelLineRow from './ParcelLineRow.vue'
import ParcelRuleBlock from './ParcelRuleBlock.vue'
import ParcelSizeCard from './ParcelSizeCard.vue'

// join: the store's own page, which leads to joining; chat: where "问商家"
// goes; storeName: the name as the store's page shows it, in the reader's language
const props = defineProps<{ slug: string; info?: ParcelStoreInfo | null; join?: boolean; chat?: string; storeName?: string }>()
const emit = defineEmits<{ reviews: [] }>()
const loaded = ref<ParcelStoreInfo | null>(null), error = ref('')
const s = computed(() => props.info ?? loaded.value)
// Another store on this same page (the template's block gave up and this one
// reads for itself): nothing of the store before stays, and an answer is
// used only while it is still the last asked for. Before, a failure or a
// late answer left the store before's lines, prices and quote under the
// new store's address (review 21f1e0c F08+F09a+F09b-9).
const loadTurn = latest()
watch(() => [props.slug, !!props.info] as const, async ([slug], was) => {
  const mine = loadTurn.next()
  if (was && was[0] !== slug) otherStore()
  if (props.info) return
  try {
    const r = await get<ParcelStoreInfo>(withTry(slug, `/stores/${slug}/parcel`))
    if (mine()) { loaded.value = r; error.value = '' }
  } catch (e) { if (mine()) error.value = (e as Error).message }
}, { immediate: true })
function otherStore() {
  loaded.value = null; error.value = ''
  own.value = blank(); noQuote(); ownErr.value = ''
  open.value = null; rule.value = ''
}
const cur = computed(() => s.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const me = computed(() => s.value?.me ?? null)
// two columns: the store's own page on a computer
const pc = computed(() => !!props.join && wide.value)
const joinTo = computed(() => `/me/parcels/${props.slug}?tab=${me.value ? 'parcels' : 'address'}`)
const warehouses = computed(() => [...new Set((s.value?.lines ?? []).map(l => l.warehouse_name).filter(Boolean))])

// ---- the weight picked, or the parcel described ----
const w = ref(5000)
// the server's quote for the parcel the customer described, and that parcel in words
const quote = ref<StoreQuote | null>(null), asked = ref('')
const rows = computed(() => {
  const lines = s.value?.lines ?? [], r = pickRows(lines, w.value, quote.value?.quotes, quote.value ? quote.value.sized : true)
  return lines.map((l, i) => ({ l, r: r[i] }))
})
// The quote on the page is the last thing asked for: a weight picked after
// 估一下 was pressed drops the answer still on its way, and a quote that
// failed takes the one before with it. A slow answer for 3 kg came over the
// 10 kg picked since, and a refusal left the 3 kg prices beside its error
// (review 21f1e0c F08+F09a+F09b-8).
const quoteTurn = latest()
const blank = () => ({ kg: '', l: '', w: '', h: '' })
const own = ref(blank())
const ownOpen = ref(false), ownErr = ref(''), ownBusy = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
function noQuote() { clearTimeout(timer); quoteTurn.next(); ownBusy.value = false; quote.value = null; asked.value = '' }
onBeforeUnmount(() => { clearTimeout(timer); quoteTurn.next() })
// a weight tapped is the parcel's weight: the sides typed stay with it
function pickW(g: number) { w.value = g; own.value.kg = '' }
const tapped = (g: number) => w.value === g && !own.value.kg.trim()
// What the customer types is priced as they type, a moment after the last
// key, so the volume weight is there before they look for a button; 估一下
// (and Enter) asks at once and says what is missing. Numbers that cannot be
// priced yet, two sides of three, take the prices of the ones before away.
watch([own, w], () => {
  const p = parseSize(own.value.kg, own.value.l, own.value.w, own.value.h)
  ownErr.value = ''
  if (typeof p === 'string') {
    noQuote()
    if (p !== 'empty' && p !== 'sides') ownErr.value = why(p)
    return
  }
  clearTimeout(timer); quoteTurn.next(); ownBusy.value = true
  timer = setTimeout(() => void estimate(), 400)
}, { deep: true })
const why = (p: string) => t('jy.h.own_err_' + p, { kg: MAX_KG.toLocaleString(), cm: MAX_SIDE })
// estimate asks the server for the parcel typed: without a weight, at the one tapped above
async function estimate() {
  clearTimeout(timer)
  ownErr.value = ''
  const p = parseSize(own.value.kg, own.value.l, own.value.w, own.value.h)
  if (typeof p === 'string') { ownErr.value = why(p); return }
  const typedKg = Number(p.kg) > 0 ? p.kg : String(w.value / 1000), sized = Number(p.l) > 0
  const q = new URLSearchParams({ kg: typedKg })
  if (sized) { q.set('l', p.l); q.set('w', p.w); q.set('h', p.h) }
  const mine = quoteTurn.next()
  ownBusy.value = true
  try {
    const r = await get<StoreQuote>(withTry(props.slug, `/stores/${props.slug}/parcel/quote?${q}`))
    if (!mine()) return
    quote.value = r
    asked.value = [kg(Math.round(Number(typedKg) * 1000)), sized ? `${p.l}×${p.w}×${p.h} cm` : ''].filter(Boolean).join(' · ')
  } catch (e) {
    if (!mine()) return
    quote.value = null; asked.value = ''
    ownErr.value = (e as Error).message
  }
  ownBusy.value = false
}
const SIDES = ['l', 'w', 'h'] as const

// ---- a line, opened ----
const open = ref<ParcelLine | null>(null)
const allGoods = GOODS

// ---- the rules, as tiles; a tile opens its rule in full ----
type Rule = 'storage' | 'extras' | 'rules' | 'times'
const rule = ref<Rule | ''>('')
const RULE_TITLE: Record<Rule, string> = { storage: 'jy.h.storage', extras: 'jy.c.extras_list', rules: 'jy.r.title', times: 'jy.h.times' }
const timed = computed(() => (s.value?.lines ?? []).filter(l => l.stats?.median != null))
const top = computed(() => topLine(s.value?.lines ?? []))
const extrasFrom = computed(() => Math.min(...(s.value?.extras ?? []).map(x => x.price)))
const few = (names: string[], n = 3) => names.slice(0, n).join(' · ') + (names.length > n ? ' …' : '')
const ruleD = computed(() => {
  const r = s.value?.rules
  if (!r) return ''
  if (r.limit.length) return t('jy.h.t_rules_d', { names: few(r.limit.map(ruleName), 3), n: r.limit.length })
  return r.store.length ? t('jy.h.t_rules_store', { n: r.store.length }) : ''
})
// the fourth step: how the boxes reach the customer
const lastStep = computed(() => {
  const pts = !!s.value?.points.length, door = !!s.value?.door
  return t(pts && door ? 'jy.h.s4d_both' : pts ? 'jy.h.s4d_point' : door ? 'jy.h.s4d_door' : 'jy.h.s4d')
})

// ---- the pickup points: a map of the first where the platform has a maps key ----
const mapKey = ref('')
watch(() => s.value?.points.length, n => { if (n) void mapsKey().then(k => { mapKey.value = k }) }, { immediate: true })
const pointMap = (p: ParcelPoint) => p.lat != null && p.lng != null ? staticMap(mapKey.value, { lat: p.lat, lng: p.lng }, 340, 120) : ''

const rv = computed(() => s.value?.reviews)
const star = (n: number | undefined) => (n ?? 0).toFixed(1)

// ---- copying the mark and the address ----
const copied = ref('')
async function copy(text: string, what: string) {
  try { await navigator.clipboard.writeText(text) } catch { window.prompt(t('jy.c.copy'), text); return }
  copied.value = what
  setTimeout(() => { if (copied.value === what) copied.value = '' }, 1600)
}
</script>

<template>
  <div class="ph-home" :class="{ pc }" data-testid="parcel-home">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="s">
      <div class="ph-main">
        <!-- the member's page: what it is, at the top (the store's page has it in its header) -->
        <div v-if="!join" class="facts">
          <span v-if="s.checked" class="tg ok" data-testid="ph-checked">✓ {{ t('jy.h.checked') }}</span>
          <span v-for="x in warehouses" :key="x" class="tg gold">{{ t('jy.h.warehouse', { name: x }) }}</span>
          <span v-if="s.points.length" class="tg">{{ t('jy.h.points_n', { n: s.points.length }) }}</span>
          <span v-if="s.door" class="tg">{{ t('jy.h.door_from', { fee: m(s.door.fee_from) }) }}</span>
          <span v-if="s.shipped_90" class="tg">{{ t('jy.h.shipped', { n: s.shipped_90 }) }}</span>
        </div>

        <!-- what it costs: pick a weight, or type the parcel -->
        <section class="card est" data-testid="ph-est">
          <h3 v-if="pc">{{ t('jy.h.lines') }}<small>{{ t('jy.h.est_sub') }}</small></h3>
          <h3 v-else data-testid="ph-est-title">{{ quote ? t('jy.h.est_own', { what: asked }) : t('jy.h.est_q', { w: kg(w) }) }}</h3>
          <div class="wts">
            <span v-if="pc" class="lbl">{{ t('jy.h.how_heavy') }}</span>
            <button v-for="g in WEIGHTS" :key="g" type="button" class="wt" :class="{ on: tapped(g) }" :aria-pressed="tapped(g)" data-testid="ph-w" :data-g="g" @click="pickW(g)">{{ kg(g) }}</button>
            <button v-if="!pc" type="button" class="wt own" :class="{ on: !!quote }" data-testid="ph-own" @click="ownOpen = true">{{ t('jy.h.own') }}</button>
            <label v-else class="ownkg"><span>{{ t('jy.h.own_or') }}</span>
              <span class="dim" :class="{ on: own.kg.trim() }"><input v-model="own.kg" inputmode="decimal" autocomplete="off" :placeholder="t('jy.h.own_kg')" :aria-label="t('jy.h.own_kg') + ' kg'" data-testid="ph-own-kg" @keydown.enter.prevent="estimate()" /><em>kg</em></span></label>
          </div>
          <form v-if="pc" class="wts sides" @submit.prevent="estimate()">
            <span class="lbl">{{ t('jy.h.how_big') }}</span>
            <template v-for="(k, i) in SIDES" :key="k"><i v-if="i" aria-hidden="true">×</i>
              <label class="dim"><span>{{ t('jy.h.side_' + k) }}</span><input v-model="own[k]" inputmode="decimal" autocomplete="off" :data-testid="'ph-own-' + k" /><em>cm</em></label></template>
            <button class="btn small" data-testid="ph-own-go">{{ t('jy.h.own_go') }}</button>
            <button v-if="quote" type="button" class="linkish" data-testid="ph-own-clear" @click="own = blank()">{{ t('jy.sh.clear') }}</button>
          </form>
          <p v-if="pc && ownErr" class="err small" data-testid="ph-own-err">{{ ownErr }}</p>
          <ParcelSizeCard v-if="(pc || quote?.sized) && s.lines.length" :quote="quote" :lines="s.lines" :busy="ownBusy" />
          <button v-if="!pc && quote" type="button" class="linkish clr" data-testid="ph-own-clear" @click="own = blank()">{{ t('jy.h.sz_clear') }}</button>
          <p v-if="!s.lines.length" class="muted small">{{ t('jy.h.no_lines') }}</p>
          <div v-else class="ltable">
            <div v-if="pc" class="th"><span></span><span>{{ t('jy.h.th_line') }}</span><span>{{ quote ? t('jy.h.th_price_own') : t('jy.h.th_price', { w: kg(w) }) }}</span><span>{{ t('jy.h.th_time') }}</span><span>{{ t('jy.h.th_goods') }}</span><span></span></div>
            <ParcelLineRow v-for="x in rows" :key="x.l.id" :l="x.l" :r="x.r" :cur="cur" :pc="pc" :quoted="!!quote" @click="open = x.l" />
          </div>
          <p class="note"><span aria-hidden="true">ⓘ</span>{{ t('jy.h.est_note') }}</p>
        </section>

        <!-- a first timer: four steps -->
        <section v-if="join && !me" class="card" data-testid="ph-steps">
          <h3>{{ t('jy.h.steps') }}</h3>
          <ol class="steps4">
            <li v-for="(k, i) in ['s1', 's2', 's3', 's4']" :key="k"><span class="ic"><i>{{ i + 1 }}</i>
              <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
                <path v-if="k === 's1'" d="M8.5 14.5a4.5 4.5 0 1 1 3.2-1.3L20 21m-4-4 2-2" />
                <path v-else-if="k === 's2'" d="M5 8h14l-1.2 12H6.2zM9 8V6.5a3 3 0 0 1 6 0V8" />
                <path v-else-if="k === 's3'" d="M4 8h3l1.5-2h7L17 8h3v11H4zM12 16.5a3 3 0 1 0 0-6 3 3 0 0 0 0 6z" />
                <path v-else d="M2.5 6.5h11v9h-11zM13.5 9.5h4l3 3v3h-7M6.5 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6zM17 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6z" />
              </svg></span>
              <b>{{ t('jy.h.' + k) }}</b><span>{{ k === 's4' ? lastStep : t('jy.h.' + k + 'd') }}</span></li>
          </ol>
        </section>

        <!-- the rules: tiles that open on a phone, three cards on a computer -->
        <template v-if="!pc">
          <h3 class="sec">{{ t('jy.h.rules') }}<small>{{ t('jy.h.rules_sub') }}</small></h3>
          <div class="tiles">
            <button type="button" class="tile" data-testid="ph-tile-storage" @click="rule = 'storage'">
              <span class="k">{{ t('jy.h.storage') }}</span>
              <span class="v">{{ t('jy.days_n', { n: s.free_days }) }} <small>{{ t('jy.h.free') }}</small></span>
              <span class="d">{{ t('jy.h.t_storage_d', { fee: m(s.per_day), n: s.max_days }) }}</span></button>
            <button v-if="s.extras.length" type="button" class="tile" data-testid="ph-tile-extras" @click="rule = 'extras'">
              <span class="k">{{ t('jy.h.extras') }}</span>
              <span class="v">{{ t('jy.h.t_extras_v', { n: s.extras.length }) }} <small>{{ t('jy.h.from', { price: m(extrasFrom) }) }}</small></span>
              <span class="d">{{ few(s.extras.map(extraName)) }}</span><span class="go">{{ t('jy.h.see_prices') }}</span></button>
            <button v-if="s.rules" type="button" class="tile" data-testid="ph-tile-rules" @click="rule = 'rules'">
              <span class="k">{{ t('jy.r.title') }}</span>
              <span class="v">{{ t('jy.h.t_rules_v', { n: s.rules.ban.length }) }} <small>{{ t('jy.h.t_rules_no') }}</small></span>
              <span class="d">{{ ruleD }}</span><span class="go">{{ t('jy.h.see_list') }}</span></button>
            <button v-if="top" type="button" class="tile" data-testid="ph-tile-times" @click="rule = 'times'">
              <span class="k">{{ t('jy.sh.real') }}</span>
              <span class="v">{{ t('jy.days_n', { n: Math.round(top.stats!.median! * 10) / 10 }) }} <small>{{ t('jy.h.t_times_of', { line: lineName(top) }) }}</small></span>
              <span class="d">{{ t('jy.h.t_times_d', { pct: top.stats!.on_time ?? 0 }) }}</span><span class="go">{{ t('jy.h.see_lines') }}</span></button>
          </div>
        </template>
        <div v-else class="rules3">
          <section class="card">
            <h3>{{ t('jy.h.storage') }}</h3>
            <div class="tiles3">
              <div><b>{{ t('jy.days_n', { n: s.free_days }) }}</b><span>{{ t('jy.h.free') }}</span></div>
              <div><b>{{ m(s.per_day) }}</b><span>{{ t('jy.h.over_each') }}</span></div>
              <div><b>{{ t('jy.days_n', { n: s.max_days }) }}</b><span>{{ t('jy.h.longest') }}</span></div>
            </div>
            <p class="small muted">{{ t('jy.h.over_note') }}</p>
          </section>
          <section v-if="s.extras.length" class="card">
            <h3>{{ t('jy.h.extras') }}</h3>
            <div v-for="x in s.extras" :key="x.id" class="kv"><span>{{ extraName(x) }}</span><b>{{ m(x.price) }} {{ perText(x.per) }}</b></div>
          </section>
          <section v-if="s.rules" class="card" data-testid="ph-rules">
            <h3>{{ t('jy.r.title') }}</h3>
            <div class="ban"><span class="bx no">{{ t('jy.h.ban_n', { n: s.rules.ban.length }) }}</span>
              <span>{{ few(s.rules.ban.map(ruleName), 6) }} <button type="button" class="linkish" data-testid="ph-rules-all" @click="rule = 'rules'">{{ t('jy.h.all_more') }}</button></span></div>
            <div v-if="s.rules.limit.length" class="ban"><span class="bx lim">{{ t('jy.h.limit_n', { n: s.rules.limit.length }) }}</span>
              <span>{{ s.rules.limit.map(ruleName).join(' · ') }}{{ t('jy.h.limit_d') }}</span></div>
            <template v-if="s.rules.store.length">
              <b class="small">{{ t('jy.r.store') }}</b>
              <div v-for="r in s.rules.store" :key="r.name" class="small" data-testid="ph-store-rule">· {{ r.name }}<span v-if="r.note" class="muted"> · {{ r.note }}</span></div>
            </template>
          </section>
        </div>
      </div>

      <aside class="ph-side">
        <!-- joined: the mark and the warehouse address, to copy (first on a phone) -->
        <section v-if="join && me" class="card addr" data-testid="ph-addr">
          <div class="mk"><span>{{ t('jy.h.my_mark') }}</span><b data-testid="ph-mark">{{ me.mark }}</b>
            <button type="button" class="btn small" @click="copy(me.mark, 'mark')">{{ copied === 'mark' ? t('jy.c.copied') : t('jy.c.copy') }}</button></div>
          <template v-for="a in me.addresses" :key="a.warehouse_id">
            <b v-if="me.addresses.length > 1" class="small">{{ a.name }}</b>
            <div class="lines">
              <div><span>{{ t('jy.c.receiver') }}</span>{{ a.contact }}</div>
              <div><span>{{ t('jy.c.phone') }}</span>{{ a.phone }}</div>
              <div><span>{{ t('jy.c.address') }}</span>{{ [a.region, a.address, a.postcode].filter(Boolean).join(' ') }}</div>
            </div>
            <div class="afoot"><span>{{ t('jy.h.addr_tip') }}</span>
              <button type="button" class="btn primary small" data-testid="ph-copy-all" @click="copy(a.full, 'a' + a.warehouse_id)">{{ copied === 'a' + a.warehouse_id ? t('jy.c.copied') : t('jy.c.copy_all') }}</button></div>
          </template>
          <router-link v-if="pc" class="btn primary block big" :to="joinTo" data-testid="ph-join">{{ t('jy.h.mine') }}</router-link>
        </section>
        <!-- on a computer: what joining gives, and the button -->
        <section v-else-if="pc" class="card joincard" data-testid="ph-joincard">
          <div class="jhead"><b>{{ t('jy.h.join_title', { name: storeName || s.name }) }}</b><span>{{ t('jy.h.join_sub') }}</span></div>
          <div class="jbody">
            <ol class="gets"><li>{{ t('jy.h.get1') }}</li><li>{{ t('jy.h.get2') }}</li><li>{{ t('jy.h.get3') }}</li></ol>
            <router-link class="btn primary block big" :to="joinTo" data-testid="ph-join">{{ t('jy.h.join') }}</router-link>
            <router-link v-if="chat" class="btn block" :to="chat" data-testid="ph-ask">{{ t('jy.h.ask') }}</router-link>
          </div>
        </section>

        <section v-if="s.points.length || s.door" class="card pts" data-testid="ph-points">
          <h3>{{ t('jy.h.points_door') }}</h3>
          <template v-for="(p, i) in s.points" :key="p.id">
            <img v-if="i === 0 && pointMap(p)" :src="pointMap(p)" class="map" alt="" loading="lazy" />
            <div class="pt"><b>{{ p.name }}</b><span>{{ p.address }}</span>
              <span class="muted">{{ p.hours }}<template v-if="p.phone"> · {{ p.phone }}</template> · {{ t('jy.c.o.keep', { n: p.keep_days }) }}</span></div>
          </template>
          <div v-if="s.door" class="door">{{ t('jy.h.door', { fee: m(s.door.fee_from) }) }}</div>
        </section>

        <section v-if="rv && rv.parcel" class="card revs" data-testid="ph-reviews">
          <h3>{{ t('jy.rv.title') }}<button v-if="join" type="button" class="more" data-testid="ph-reviews-all" @click="emit('reviews')">{{ t('jy.h.rv_n', { n: rv.parcel }) }}</button></h3>
          <div class="rv"><b class="big">★ {{ star(rv.average) }}</b>
            <span>{{ t('jy.rv.speed') }} {{ star(rv.speed) }}</span><span>{{ t('jy.rv.packing') }} {{ star(rv.packaging) }}</span><span>{{ t('jy.rv.service') }} {{ star(rv.service) }}</span></div>
        </section>
      </aside>

      <!-- a phone: ask the store, and join (or go to my parcels) -->
      <div v-if="join && !pc" class="joinbar">
        <router-link v-if="chat" class="btn ask" :to="chat" data-testid="ph-ask">
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M4.5 5.5h15v10h-9l-4 3.5v-3.5h-2z" /></svg>{{ t('jy.h.ask') }}</router-link>
        <router-link class="btn primary cta" :to="joinTo" data-testid="ph-join">{{ me ? t('jy.h.mine') : t('jy.h.join') }}</router-link>
      </div>
    </template>

    <!-- a line, opened -->
    <div v-if="open && s" class="sheet-mask" @click.self="open = null">
      <div class="sheet" data-testid="ph-line-sheet">
        <div class="sheet-head row between"><b>{{ lineName(open) }}</b><button class="btn link" :aria-label="t('close')" @click="open = null">×</button></div>
        <div class="sheet-body">
          <p class="small muted">{{ open.warehouse_name }} · {{ t('jy.h.promise', { days: days(open) }) }} · {{ statsText(open.stats) }}</p>
          <div class="card-in">
            <div v-if="open.plan.calc === 'first_extra'">
              <div class="kv"><span>{{ t('jy.h.first_w', { kg: kg(open.plan.first_g) }) }}</span><b>{{ m(open.plan.first_price) }}</b></div>
              <div class="kv"><span>{{ t('jy.h.extra_w', { kg: kg(open.plan.extra_g) }) }}</span><b>{{ m(open.plan.extra_price) }}</b></div>
            </div>
            <div v-else-if="open.plan.calc === 'tiers'">
              <div v-for="(x, i) in open.plan.tiers" :key="i" class="kv"><span>{{ x.upto_g ? t('jy.h.upto', { kg: kg(x.upto_g) }) : t('jy.h.above', { kg: kg(open.plan.tiers[i - 1]?.upto_g ?? 0) }) }}</span><b>{{ m(x.per_kg) }}/kg</b></div>
            </div>
            <div v-else class="kv"><span>{{ t('jy.h.by_volume') }}</span><b>{{ m(open.plan.cbm_price) }}/m³</b></div>
            <div class="how small">
              <template v-if="open.plan.calc === 'volume'">{{ t('jy.h.how_volume', { min: cbm(open.plan.min_cc || 0) }) }}</template>
              <template v-else>{{ t('jy.h.how_weight', { n: open.plan.divisor || 6000 }) }}<br />{{ t('jy.h.how_step', { kg: kg(open.plan.step_g), min: kg(open.plan.min_g || open.plan.first_g || 0) }) }}</template>
            </div>
          </div>
          <template v-if="open.refs?.length">
            <b class="sub">{{ t('jy.h.refs') }}</b>
            <div class="refs" data-testid="ph-refs"><div v-for="r in open.refs" :key="(r.g ?? 0) + '-' + (r.cc ?? 0)" :class="{ on: !quote && r.g === w }"><span class="muted small">{{ refLabel(r) }}</span><b>{{ m(r.total) }}</b></div></div>
          </template>
          <p v-if="open.plan.over_fee" class="small muted">{{ t('jy.h.over_fee', { kg: kg(open.plan.over_g), cm: open.plan.over_cm, fee: m(open.plan.over_fee) }) }}</p>
          <p v-if="open.fixed_fee" class="small muted">{{ open.fixed_name }} {{ m(open.fixed_fee) }}</p>
          <div class="card-in">
            <div class="kv"><span>{{ t('jy.h.takes') }}</span><span class="tags"><span v-for="g in allGoods" :key="g" class="tg" :class="open.goods.includes(g) ? 'ok' : 'no'">{{ goodsText(g) }}</span></span></div>
            <div class="kv"><span>{{ t('jy.h.customs') }}</span><span>{{ open.customs }} · {{ t(open.tax_included ? 'jy.tax_in' : 'jy.tax_out') }}</span></div>
            <div class="kv"><span>{{ t('jy.h.depart') }}</span><span>{{ departText(open.depart_days) }}<template v-if="open.next">；{{ nextText(open.next) }}</template></span></div>
            <div v-if="open.insure_bp && s.insurable" class="kv"><span>{{ t('jy.insure') }}</span><span>{{ t('jy.insure_rate', { pct: open.insure_bp / 100 + '%', min: m(open.insure_min) }) }}</span></div>
          </div>
          <p class="small muted">{{ t('jy.h.est_note') }}</p>
        </div>
        <div v-if="join" class="sheet-foot"><router-link class="btn primary block big" :to="joinTo">{{ me ? t('jy.h.mine') : t('jy.h.join') }}</router-link></div>
      </div>
    </div>

    <!-- a rule in full -->
    <div v-if="rule && s" class="sheet-mask" @click.self="rule = ''">
      <div class="sheet" data-testid="ph-rule-sheet">
        <div class="sheet-head row between"><b>{{ t(RULE_TITLE[rule]) }}</b><button class="btn link" :aria-label="t('close')" @click="rule = ''">×</button></div>
        <div class="sheet-body"><ParcelRuleBlock :s="s" :kind="rule" /></div>
      </div>
    </div>

    <!-- the parcel, typed (a phone) -->
    <div v-if="ownOpen && s" class="sheet-mask" @click.self="ownOpen = false">
      <form class="sheet" data-testid="ph-own-sheet" @submit.prevent="estimate()">
        <div class="sheet-head row between"><b>{{ t('jy.h.own_title') }}</b><button type="button" class="btn link" :aria-label="t('close')" @click="ownOpen = false">×</button></div>
        <div class="sheet-body">
          <div class="ownf card-in">
            <label class="fr"><span>{{ t('jy.h.own_kg') }}</span><span class="dim"><input v-model="own.kg" inputmode="decimal" autocomplete="off" :placeholder="String(w / 1000)" data-testid="ph-own-kg" /><em>kg</em></span></label>
            <div class="fr">
              <template v-for="(k, i) in SIDES" :key="k"><i v-if="i" aria-hidden="true">×</i>
                <label class="dim up"><span>{{ t('jy.h.side_' + k) }} cm</span><input v-model="own[k]" inputmode="decimal" autocomplete="off" :data-testid="'ph-own-' + k" /></label></template></div>
          </div>
          <p v-if="ownErr" class="err small" data-testid="ph-own-err">{{ ownErr }}</p>
          <ParcelSizeCard :quote="quote" :lines="s.lines" :busy="ownBusy" class="szc" />
          <button class="btn primary block" data-testid="ph-own-go">{{ t('jy.h.own_go') }}</button>
          <div v-if="quote" class="ltable card-in" data-testid="ph-own-rows">
            <ParcelLineRow v-for="x in rows" :key="x.l.id" :l="x.l" :r="x.r" :cur="cur" quoted tag="div" />
          </div>
          <p class="note"><span aria-hidden="true">ⓘ</span>{{ t('jy.h.est_note') }}</p>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
/* a phone: one column; the address of a joined customer comes first */
.ph-home { display: flex; flex-direction: column; gap: 10px; }
.ph-main, .ph-side { display: contents; }
.addr { order: -1; }
.card { display: grid; gap: 8px; background: var(--paper, #fff); border: 0; border-radius: 14px; padding: 12px 14px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); }
.card h3 { font-size: 15px; font-weight: 700; display: flex; align-items: baseline; gap: 8px; margin: 0; }
.card h3 small, .sec small { font-size: 12px; font-weight: 400; color: var(--muted); }
.sec { font-size: 15px; font-weight: 700; margin: 6px 4px 0; display: flex; align-items: baseline; gap: 8px; }
.facts, .tags { display: flex; flex-wrap: wrap; gap: 6px; }
.tg { font-size: 12px; padding: 2px 8px; border-radius: 6px; background: #f3ece2; color: var(--ink); }
.tg.ok { background: #e6f4ea; color: #1e7b3a; }
.tg.gold { background: #fff4dc; color: #8a5a00; border: 1px solid #f0d9a8; }
.tg.no { text-decoration: line-through; opacity: .55; }
.muted { color: var(--muted); }
.err { color: var(--bad, #c0392b); margin: 0; }
.linkish.clr { justify-self: start; margin: 0; font-size: 13px; }
.linkish { border: 0; background: none; padding: 0; margin-inline-start: 8px; color: var(--red); font: inherit; cursor: pointer; }

/* the weights */
.wts { display: flex; gap: 6px; align-items: center; }
.wt { flex: 1; min-width: 0; border: 1px solid var(--line, #eadfce); background: #fff; border-radius: 10px; padding: 6px 2px; font: inherit; font-size: 14px; font-weight: 600; color: var(--ink); white-space: nowrap; cursor: pointer; }
.wt.on { background: var(--red); color: #fff; border-color: var(--red); }
.wt.own { flex: 1.3; color: var(--muted); font-weight: 400; border-style: dashed; overflow: hidden; text-overflow: ellipsis; }
.wt.own.on { color: #fff; font-weight: 600; border-style: solid; }
.ltable { display: grid; }
.note { display: flex; gap: 6px; align-items: flex-start; margin: 0; font-size: 12px; line-height: 1.5; color: #8a6d4f; padding: 7px 10px; border-radius: 10px; background: rgba(251, 231, 179, .45); border: 1px dashed #e7c98e; }
.note > span { color: #c9962b; }

/* four steps along a dashed line */
.steps4 { list-style: none; margin: 4px 0 0; padding: 0; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 4px; position: relative; }
.steps4::before { content: ''; position: absolute; inset-inline: 12%; top: 20px; border-top: 1.5px dashed #e3c78e; }
.steps4 li { display: grid; justify-items: center; text-align: center; gap: 4px; font-size: 12px; line-height: 1.35; position: relative; z-index: 1; }
.steps4 .ic { width: 40px; height: 40px; border-radius: 50%; background: #fff3d6; color: var(--red); display: grid; place-items: center; box-shadow: inset 0 0 0 1.5px #ecc97a; position: relative; }
.steps4 .ic i { position: absolute; top: -4px; inset-inline-end: -6px; font-style: normal; width: 17px; height: 17px; border-radius: 50%; background: var(--red); color: #fff; font-size: 11px; font-weight: 700; display: grid; place-items: center; }
.steps4 b { font-size: 13px; }
.steps4 span { color: var(--muted); }

/* the rules as tiles */
.tiles { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.tile { display: grid; gap: 3px; align-content: start; text-align: start; background: var(--paper, #fff); border: 0; border-radius: 14px; padding: 11px 12px; box-shadow: 0 2px 10px rgba(90, 40, 15, .07); font: inherit; color: inherit; cursor: pointer; }
.tile .k { font-size: 12px; color: var(--muted); }
.tile .v { font-size: 17px; font-weight: 700; }
.tile .v small { font-size: 12px; font-weight: 400; color: var(--muted); }
.tile .d { font-size: 12px; color: var(--muted); line-height: 1.45; }
.tile .go { font-size: 12px; color: var(--red); margin-top: 2px; }

/* joined: the mark and the address on gold */
.addr { background: linear-gradient(180deg, #fff7e6, #fff2d6); box-shadow: inset 0 0 0 1px #efd29a; }
.mk { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.mk > span { font-size: 12px; color: var(--muted); }
.mk b { flex: 1; font-size: 22px; letter-spacing: .5px; color: var(--red); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.lines { background: #fff; border-radius: 10px; padding: 8px 10px; font-size: 13px; line-height: 1.6; border: 1px solid #f1e0bd; overflow-wrap: anywhere; }
.lines span { color: var(--muted); display: inline-block; min-width: 4.5em; margin-inline-end: 6px; }
.afoot { display: flex; align-items: center; gap: 8px; font-size: 12px; color: #8a6d4f; }
.afoot > span { flex: 1; }
.afoot .btn { flex: none; }
.btn.small { border-radius: 999px; }

/* the points and the reviews */
.map { display: block; width: 100%; height: 110px; object-fit: cover; border-radius: 10px; background: #e9e1d1; }
.pt { display: grid; gap: 1px; font-size: 13px; }
.pt b { font-size: 14px; }
.door { font-size: 13px; padding-top: 8px; border-top: 1px dashed #eadfce; }
.revs h3 .more { margin-inline-start: auto; border: 0; background: none; padding: 0; color: var(--muted); font: inherit; font-size: 12px; font-weight: 400; cursor: pointer; }
.rv { display: flex; align-items: baseline; gap: 12px; flex-wrap: wrap; font-size: 13px; }
.rv .big { font-size: 20px; color: #d99a1e; }

/* a phone: ask and join, at the foot */
.joinbar { position: sticky; bottom: calc(var(--tabbar-h, 0px) + env(safe-area-inset-bottom) + 8px); z-index: 5; display: flex; gap: 10px; padding: 8px; margin: 0 -4px; border-radius: 16px; background: rgba(255, 250, 242, .96); box-shadow: 0 -2px 14px rgba(90, 40, 15, .1); }
.joinbar .ask { flex: none; display: inline-flex; align-items: center; gap: 5px; border-radius: 999px; background: #fffaf2; border-color: #d9c7ae; }
.joinbar .cta { flex: 1; min-width: 0; white-space: normal; line-height: 1.25; border-radius: 999px; font-weight: 700; font-size: 15px; background: var(--red); border-color: var(--red); }

/* sheets */
.card-in { background: #fff; border-radius: 12px; padding: 4px 12px; border: 1px solid #f1e6d6; }
.kv { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 7px 0; border-bottom: 1px solid #f1e6d6; }
.kv:last-child { border-bottom: 0; }
.kv > :first-child { flex: none; max-width: 45%; }
.kv > :last-child { text-align: end; min-width: 0; }
.kv .tags { justify-content: flex-end; }
.how { background: #faf4ea; border-radius: 8px; padding: 8px 10px; margin: 6px 0 8px; line-height: 1.6; }
.sub { display: block; margin: 12px 0 6px; }
.refs { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; margin-bottom: 8px; }
.refs > div { display: grid; justify-items: center; background: #faf4ea; border-radius: 8px; padding: 6px 2px; }
.refs > div.on { background: #fff; box-shadow: inset 0 0 0 1.5px var(--red); }
.refs > div.on b { color: var(--red); }
.sheet-body > .card-in, .sheet-body > .btn, .sheet-body > .ltable, .sheet-body > .err { margin-bottom: 10px; }
.ownf { padding: 8px 12px; display: grid; gap: 8px; }
.fr { display: flex; align-items: center; gap: 6px; }
.fr > span:first-child { flex: none; min-width: 3em; max-width: 30%; font-size: 14px; }
.fr i, .fr em, .sides > i { font-style: normal; color: var(--muted); }
/* one number in a box, with what it is before it and its unit after */
.dim { flex: 1; min-width: 0; display: flex; align-items: center; gap: 5px; border: 1px solid #e3d3bb; border-radius: 10px; padding: 0 10px; background: #fff; cursor: text; }
.dim:focus-within { border-color: var(--red); box-shadow: 0 0 0 1px var(--red); }
.dim > span, .dim em { flex: none; font-style: normal; font-size: 12px; color: var(--muted); white-space: nowrap; }
.dim input { flex: 1; min-width: 0; width: 100%; border: 0; outline: 0; box-shadow: none; background: none; padding: 8px 0; font: inherit; font-variant-numeric: tabular-nums; }
/* the three sides on a phone: what it is above the number, so a long word leaves the number its room */
.dim.up { flex-direction: column; align-items: stretch; gap: 0; padding: 5px 10px 0; }
.dim.up > span { overflow: hidden; text-overflow: ellipsis; }
.dim.up input { padding: 2px 0 6px; font-size: 17px; }
.sheet-body > .szc { margin-bottom: 10px; }

/* a computer: two columns; joining, the points and the reviews stay in view */
.ph-home.pc { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 20px; align-items: start; }
.pc .ph-main { display: grid; gap: 16px; min-width: 0; }
.pc .ph-side { display: grid; gap: 16px; position: sticky; top: 64px; }
.pc .addr { order: 0; }
.pc .card { padding: 18px 20px; border-radius: 16px; }
.pc .card h3 { font-size: 17px; }
.pc .wts { gap: 8px; flex-wrap: wrap; }
.pc .wts .lbl { font-weight: 700; margin-inline-end: 4px; }
.pc .wt { flex: none; padding: 7px 20px; font-size: 15px; }
.ownkg { display: flex; align-items: center; gap: 8px; margin-inline-start: 8px; }
.ownkg > span:first-child { color: var(--muted); white-space: nowrap; }
.ownkg .dim { flex: none; width: 120px; }
.ownkg .dim.on { border-color: var(--red); }
.sides .dim { flex: none; }
.sides .dim input { width: 52px; }
.sides .btn { border-radius: 999px; border-color: var(--red); color: var(--red); background: #fff; font-weight: 600; margin-inline-start: 4px; }
.pc .th { display: grid; grid-template-columns: 36px minmax(0, 1.6fr) minmax(0, .9fr) minmax(0, 1.1fr) minmax(0, 1fr) 16px; gap: 12px; padding: 6px 8px 10px; font-size: 13px; color: var(--muted); border-bottom: 1px solid #eadfce; }
.pc .th > :nth-child(2) { grid-column: 1 / 3; }
.pc .th > :first-child { display: none; }
.pc .steps4 { margin-top: 10px; }
.pc .steps4 .ic { width: 52px; height: 52px; }
.pc .steps4::before { top: 26px; }
.pc .steps4 b { font-size: 15px; }
.pc .steps4 li { font-size: 13px; gap: 6px; }
.rules3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 16px; align-items: start; }
.rules3 .card { align-content: start; }
.tiles3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; }
.tiles3 > div { background: #faf1e2; border-radius: 10px; padding: 8px 4px; text-align: center; display: grid; }
.tiles3 b { font-size: 17px; }
.tiles3 span { font-size: 12px; color: var(--muted); }
.rules3 .kv { font-size: 14px; }
.ban { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; line-height: 1.55; }
.ban .bx { flex: none; font-size: 11px; font-weight: 700; border-radius: 5px; padding: 0 6px; line-height: 19px; }
.ban .bx.no { background: #fdecea; color: var(--red); }
.ban .bx.lim { background: #fff3d6; color: #8a5a00; }
.joincard { padding: 0 !important; overflow: hidden; gap: 0; }
.jbody { display: grid; gap: 12px; padding: 16px 20px 20px; }
.jhead { display: grid; gap: 4px; padding: 16px 20px; color: #fff; background: var(--red-bg, var(--red)); }
.jhead b { font-size: 18px; }
.jhead span { font-size: 13px; opacity: .9; }
.gets { margin: 0; padding: 0; list-style: none; counter-reset: g; display: grid; gap: 10px; font-size: 14px; line-height: 1.5; }
.gets li { counter-increment: g; display: flex; gap: 10px; }
.gets li::before { content: counter(g); flex: none; width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; font-size: 12px; font-weight: 700; color: #8a5a00; background: #fff3d6; box-shadow: inset 0 0 0 1px #ecc97a; }
.joincard .btn.primary, .addr .btn.big { border-radius: 999px; background: var(--red); border-color: var(--red); font-weight: 700; }
.joincard .btn:not(.primary) { border-radius: 999px; }
@media (min-width: 768px) {
  .tiles { grid-template-columns: repeat(4, minmax(0, 1fr)); }
}
</style>
