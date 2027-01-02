<script setup lang="ts">
// 寄快递: choosing a forwarder (docs/PARCEL_DESIGN.md §4.1, §6.4, effect
// picture 01). Where to (the mall's country by default), what (general
// goods, batteries, cosmetics and liquids, food, bulky items) and about how
// heavy or big; every line of every checked forwarder of that country with
// the server's estimate, the promised days and the platform's real times,
// the rating, duties, the nearest pickup point and the next departure. In
// the 综合 order by default, which the page explains; no place is sold.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { intlTag, money, t } from '../../i18n'
import { mallCountry, mallSpot } from '../../mall'
import MePage from '../me/MePage.vue'
import { cbm, days, distText, goodsText, kg, lineName, nextText, ruleName, ruleNote, statsText, type ShipList, type ShipOffer } from '../../parcel'
import { storePath } from '../../site'

const props = defineProps<{ cc?: string }>()
const route = useRoute(), router = useRouter()
const q = (k: string) => typeof route.query[k] === 'string' ? String(route.query[k]) : ''
const GOODS = ['general', 'battery', 'liquid', 'food', 'bulky']
const MODES = ['', 'air', 'sea']
const SORTS = ['', 'price', 'days', 'rating']
const FILTERS = ['tax', 'door', 'pickup'] as const

const country = ref((props.cc || q('country') || mallCountry() || 'PH').toUpperCase())
const goods = ref<string[]>(q('goods') ? q('goods').split(',').filter(g => GOODS.includes(g)) : ['general'])
const weight = ref(q('kg')), sides = ref({ l: q('l'), w: q('w'), h: q('h') })
const mode = ref(MODES.includes(q('mode')) ? q('mode') : ''), sort = ref(SORTS.includes(q('sort')) ? q('sort') : '')
const on = ref<Record<string, boolean>>(Object.fromEntries(FILTERS.map(f => [f, q(f) === '1'])))
const list = ref<ShipList | null>(null), error = ref(''), loading = ref(false)
const sizing = ref(false), explaining = ref(false), showRules = ref(false), filtering = ref(false)

const params = computed(() => {
  const p: Record<string, string> = { country: country.value, goods: goods.value.join(',') }
  if (Number(weight.value) > 0) p.kg = String(Number(weight.value))
  const { l, w, h } = sides.value
  if (Number(l) > 0 && Number(w) > 0 && Number(h) > 0) Object.assign(p, { l, w, h })
  if (mode.value) p.mode = mode.value
  if (sort.value) p.sort = sort.value
  for (const f of FILTERS) if (on.value[f]) p[f] = '1'
  return p
})
let seq = 0
async function load() {
  const n = ++seq
  loading.value = true; error.value = ''
  const p = new URLSearchParams(params.value)
  const at = mallSpot()
  if (at) { p.set('lat', String(at.lat)); p.set('lng', String(at.lng)) }
  try {
    const r = await get<ShipList>(`/ship?${p}`)
    if (n === seq) list.value = r
  } catch (e) { if (n === seq) error.value = (e as Error).message }
  if (n === seq) loading.value = false
}
watch(params, p => {
  const { country: c, ...rest } = p
  void router.replace({ path: `/ship/${c.toLowerCase()}`, query: rest })
  void load()
}, { immediate: true })

function toggleGoods(g: string) {
  const i = goods.value.indexOf(g)
  if (i >= 0 && goods.value.length > 1) goods.value.splice(i, 1)
  else if (i < 0) goods.value.push(g)
}
const countryName = (code: string) => { try { return new Intl.DisplayNames([intlTag()], { type: 'region' }).of(code) ?? code } catch { return code } }
const countries = computed(() => {
  const l = (list.value?.countries ?? []).map(c => c.code)
  return l.includes(country.value) ? l : [country.value, ...l]
})
const sizeText = computed(() => {
  const parts: string[] = []
  if (Number(weight.value) > 0) parts.push(`${Number(weight.value)} kg`)
  const { l, w, h } = sides.value
  if (Number(l) > 0 && Number(w) > 0 && Number(h) > 0) parts.push(`${l}×${w}×${h}`)
  return parts.join(' · ') || t('jy.sh.size_none')
})
const m = (o: ShipOffer, v: number) => money(v, o.currency)
// what the estimate is for: "约，2.5 kg" or "约，0.85 m³"
const forText = (o: ShipOffer) => o.line.plan.calc === 'volume' ? cbm(o.cc ?? 0) : kg(o.charge_g)
const letter = (s: string) => [...s][0] ?? '?'
const filterCount = computed(() => FILTERS.filter(f => on.value[f]).length)
</script>

<template>
  <MePage :title="t('jy.sh.title')" back="/" open active="home">
    <div class="ask card" data-testid="ship-ask">
      <div class="two">
        <label class="box"><span class="muted small">{{ t('jy.sh.to') }}</span>
          <select v-model="country" data-testid="ship-country"><option v-for="c in countries" :key="c" :value="c">{{ countryName(c) }}</option></select></label>
        <button class="box" data-testid="ship-size" @click="sizing = true"><span class="muted small">{{ t('jy.sh.about') }}</span><b>{{ sizeText }}</b></button>
      </div>
      <div class="chips">
        <button v-for="g in GOODS" :key="g" :class="{ on: goods.includes(g) }" :data-goods="g" @click="toggleGoods(g)">{{ goodsText(g) }}</button>
      </div>
    </div>

    <nav class="modes" role="tablist">
      <button v-for="x in MODES" :key="x" role="tab" :class="{ on: mode === x }" :data-mode="x || 'all'" @click="mode = x">{{ x ? t('jy.m.' + x) : t('jy.sh.all') }}</button>
    </nav>
    <div class="sorts">
      <button v-for="x in SORTS" :key="x" :class="{ on: sort === x }" :data-sort="x || 'best'" @click="sort = x">{{ t('jy.sh.sort_' + (x || 'best')) }}</button>
      <button class="why" :aria-label="t('jy.sh.why')" data-testid="ship-why" @click="explaining = true">?</button>
      <span class="grow"></span>
      <button :class="{ on: filterCount }" data-testid="ship-filter" @click="filtering = !filtering">{{ t('jy.sh.filter') }}<template v-if="filterCount"> {{ filterCount }}</template></button>
    </div>
    <div v-if="filtering" class="chips filt">
      <button v-for="f in FILTERS" :key="f" :class="{ on: on[f] }" :data-filter="f" @click="on[f] = !on[f]">{{ t('jy.sh.f_' + f) }}</button>
    </div>

    <div v-if="error" class="banner bad">{{ error }}</div>
    <p v-if="list?.assumed" class="small muted note">{{ t('jy.sh.assumed') }}</p>
    <div v-if="list && !list.offers.length && !loading" class="card empty" data-testid="ship-none">{{ t('jy.sh.none') }}</div>

    <router-link v-for="o in list?.offers ?? []" :key="o.slug + o.line.id" :to="storePath(o.slug)" class="card offer" data-testid="ship-offer" :data-slug="o.slug" :data-line="o.line.name">
      <div class="who">
        <img v-if="o.logo" :src="o.logo" alt="" class="logo" loading="lazy" />
        <span v-else class="logo letter">{{ letter(o.store) }}</span>
        <div class="grow">
          <div class="nm"><b>{{ o.store }}</b><span v-if="o.rating" class="gold">★{{ o.rating.toFixed(1) }}</span>
            <span v-if="o.checked" class="tg ok">✓ {{ t('jy.h.checked_short') }}</span><span v-if="o.new" class="tg">{{ t('jy.sh.new_store') }}</span></div>
          <div class="small muted"><template v-if="o.point">{{ t('jy.sh.pickup_at', { name: o.point.name }) }}<template v-if="o.point.distance_m != null"> {{ distText(o.point.distance_m) }}</template> · </template>{{ t('jy.h.shipped', { n: o.shipped_90 }) }}</div>
        </div>
      </div>
      <div class="ln">
        <div class="grow"><b>{{ lineName(o.line) }}</b>
          <div class="small muted">{{ t('jy.h.promise', { days: days(o.line) }) }}<template v-if="o.line.next"> · {{ nextText(o.line.next) }}</template></div></div>
        <div class="est"><b data-testid="ship-total">{{ o.too_big ? t('jy.sh.too_big') : o.from ? t('jy.h.from', { price: m(o, o.total) }) : m(o, o.total) }}</b><span class="small muted" :data-from="o.from ? 1 : undefined">{{ t(o.from ? 'jy.sh.from_for' : 'jy.sh.about_for', { what: forText(o) }) }}</span></div>
      </div>
      <div class="small">{{ t('jy.sh.real') }} <span :class="o.line.stats?.median != null ? ((o.line.stats.on_time ?? 0) >= 85 ? 'good' : 'meh') : 'muted'">{{ statsText(o.line.stats) }}</span></div>
      <div class="tags">
        <span class="tg" :class="o.line.tax_included ? 'ok' : 'warn'">{{ t(o.line.tax_included ? 'jy.tax_in' : 'jy.tax_out') }}</span>
        <span v-if="o.point" class="tg ok">{{ t('jy.how.pickup') }}</span>
        <span v-if="o.door" class="tg ok" :class="{ warn: o.covers === false }">{{ o.covers === false ? t('jy.sh.door_out') : t('jy.how.delivery') }}</span>
        <span v-for="g in o.line.goods.filter(x => x !== 'general')" :key="g" class="tg">{{ goodsText(g) }}</span>
      </div>
    </router-link>
    <p v-if="list?.offers.length" class="small muted note">{{ t('jy.sh.est_note') }}</p>
    <button v-if="list" class="btn block" data-testid="ship-rules" @click="showRules = true">{{ t('jy.sh.rules_btn', { country: countryName(list.country) }) }}</button>

    <!-- the weight and the sides -->
    <div v-if="sizing" class="sheet-mask" @click.self="sizing = false">
      <div class="sheet" data-testid="ship-size-sheet">
        <div class="sheet-head"><b>{{ t('jy.sh.about') }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.sh.weight') }}</span><input v-model="weight" type="number" min="0" max="1000" step="0.1" inputmode="decimal" data-testid="ship-kg" /></label>
          <span class="small muted">{{ t('jy.sh.sides') }}</span>
          <div class="g3"><input v-model="sides.l" type="number" min="0" max="300" placeholder="L" data-testid="ship-l" /><input v-model="sides.w" type="number" min="0" max="300" placeholder="W" data-testid="ship-w" />
            <input v-model="sides.h" type="number" min="0" max="300" placeholder="H" data-testid="ship-h" /></div>
          <p class="small muted">{{ t('jy.sh.size_hint') }}</p>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="weight = ''; sides = { l: '', w: '', h: '' }">{{ t('jy.sh.clear') }}</button><span class="grow"></span>
          <button class="btn primary" data-testid="ship-size-ok" @click="sizing = false">{{ t('jy.sh.ok') }}</button></div>
      </div>
    </div>

    <!-- how 综合 orders (§6.4) -->
    <div v-if="explaining" class="sheet-mask" @click.self="explaining = false">
      <div class="sheet" data-testid="ship-why-sheet">
        <div class="sheet-head"><b>{{ t('jy.sh.why') }}</b></div>
        <div class="sheet-body why-list">
          <div v-for="k in ['price', 'days', 'rating']" :key="k"><b>{{ t('jy.sh.why_' + k) }}</b><p class="small muted">{{ t('jy.sh.why_' + k + '_d') }}</p></div>
          <p class="banner warn small">{{ t('jy.sh.why_fair') }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" @click="explaining = false">{{ t('jy.sh.ok') }}</button></div>
      </div>
    </div>

    <!-- what may not be sent there -->
    <div v-if="showRules && list" class="sheet-mask" @click.self="showRules = false">
      <div class="sheet" data-testid="ship-rules-sheet">
        <div class="sheet-head"><b>{{ t('jy.r.title') }} · {{ countryName(list.country) }}</b></div>
        <div class="sheet-body">
          <b>{{ t('jy.r.ban') }}</b>
          <div v-for="r in list.rules.ban" :key="r.name" class="small rl"><span class="tg bad">{{ ruleName(r) }}</span> <span class="muted">{{ ruleNote(r) }}</span></div>
          <b class="sub">{{ t('jy.r.limit') }}</b>
          <div v-for="r in list.rules.limit" :key="r.name" class="small rl"><span class="tg warn">{{ ruleName(r) }}</span> <span class="muted">{{ ruleNote(r) }}</span></div>
          <p class="small muted">{{ t('jy.r.limit_note') }}</p>
        </div>
        <div class="sheet-foot"><button class="btn primary block" @click="showRules = false">{{ t('jy.sh.ok') }}</button></div>
      </div>
    </div>
  </MePage>
</template>

<style scoped>
.ask { display: grid; gap: 10px; background: linear-gradient(180deg, #fff8ee, var(--paper)); }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.box { display: grid; gap: 2px; text-align: start; border: 1px solid #ecd9bd; border-radius: 10px; padding: 6px 10px; background: #fff; font: inherit; color: inherit; cursor: pointer; min-width: 0; }
.box select { border: 0; padding: 0; font-weight: 600; background: none; font-size: 15px; min-width: 0; }
.box b { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { border: 1px solid #e2cfb2; background: #fff; border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; color: var(--ink); }
.chips button.on { background: var(--gold); border-color: var(--gold); font-weight: 600; }
.modes { display: grid; grid-template-columns: repeat(3, 1fr); background: #f1e7d8; border-radius: 10px; padding: 3px; }
.modes button { border: 0; background: none; border-radius: 8px; padding: 7px 0; font: inherit; cursor: pointer; color: var(--muted); }
.modes button.on { background: #fff; color: var(--red); font-weight: 600; }
.sorts { display: flex; gap: 4px; align-items: center; }
.sorts button { border: 0; background: none; padding: 4px 8px; font: inherit; font-size: 13px; color: var(--muted); cursor: pointer; }
.sorts button.on { color: var(--red); font-weight: 600; }
.sorts .why { width: 22px; height: 22px; padding: 0; border-radius: 50%; border: 1px solid #d9c7ae; font-size: 12px; }
.filt { padding: 0 4px; }
.note { padding: 0 4px; margin: 0; }
.offer { display: grid; gap: 6px; color: inherit; text-decoration: none; }
.who { display: flex; gap: 10px; align-items: center; }
.logo { width: 40px; height: 40px; border-radius: 10px; object-fit: cover; flex: none; }
.letter { display: grid; place-items: center; background: #3a2a22; color: #f6d48a; font-weight: 700; font-size: 18px; }
.nm { display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; }
.gold { color: #c98a0b; font-weight: 600; }
.ln { display: flex; gap: 10px; align-items: center; background: #faf4ea; border-radius: 10px; padding: 8px 10px; }
.est { display: grid; justify-items: end; }
.est b { color: var(--red); font-size: 18px; white-space: nowrap; }
.good { color: #1e7b3a; font-weight: 600; }
.meh { color: #c2410c; font-weight: 600; }
.tags { display: flex; flex-wrap: wrap; gap: 6px; }
.tg { font-size: 12px; padding: 2px 8px; border-radius: 6px; background: #f3ece2; }
.tg.ok { background: #e6f4ea; color: #1e7b3a; }
.tg.warn { background: #fdf0e0; color: #a15c07; }
.tg.bad { background: #fde8e6; color: var(--red); }
.g3 { display: grid; grid-template-columns: repeat(3, 1fr); gap: 6px; margin-top: 4px; }
.why-list { display: grid; gap: 8px; }
.why-list p { margin: 2px 0 0; }
.rl { padding: 3px 0; }
.sub { display: block; margin-top: 12px; }
/* two offers in a row where the page is wide (docs/PAGE_WIDTH.md) */
@media (min-width: 1280px) {
  :deep(.mp-body) { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  :deep(.mp-body > :not(.offer)) { grid-column: 1 / -1; }
  .offer { align-content: start; }
}
</style>
