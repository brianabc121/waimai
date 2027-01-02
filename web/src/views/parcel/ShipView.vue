<script setup lang="ts">
// 寄快递: choosing a forwarder (docs/MALL_LISTS_DESIGN.md §4, §5;
// docs/PARCEL_DESIGN.md §4.1, §6.4). First where to, how heavy and what; then
// what sending by air or by sea means for that parcel, in days and money;
// then one card a store with its lines to compare, and the same parcel goes
// along into the store. On a computer what is asked stays on the left and
// the lines are a table. In the 综合 order by default, which the page
// explains; no place is sold. Every price is the server's (LB1); what is
// asked is in the address, so a link and the way back keep it (LB2).
import { computed, onActivated, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { intlTag, locale, money, t } from '../../i18n'
import { mall, mallCountry, mallHome, mallName, mallSpot, type MallHome } from '../../mall'
import { days, goodsText, kg, ruleName, ruleNote, type ShipList, type ShipMode, type StoreQuote } from '../../parcel'
import { pageTitle } from '../../seo'
import { storePath } from '../../site'
import { wide } from '../../wide'
import CustomerTabs from '../me/CustomerTabs.vue'
import { loadProfile } from '../me/me'
import MallLocation from '../mall/MallLocation.vue'
import MallTop from '../mall/MallTop.vue'
import LineIcon from './LineIcon.vue'
import ParcelSizeCard from './ParcelSizeCard.vue'
import ParcelSteps from './ParcelSteps.vue'
import ShipStore from './ShipStore.vue'
import { MAX_KG, MAX_SIDE, WEIGHTS, parseSize } from './parcelPick'
import { SHIP_GOODS, SHIP_KG, SHIP_ONLY, SHIP_SORTS, apart, askQuery, groupOffers, longWords, readAsk, sameBox, shipMarks, storeQuery, tappedKg, type ParcelBox, type ShipAsk } from './shipList'
import { sizeWords, volumeText } from './sizeWords'

const props = defineProps<{ cc?: string }>()
const route = useRoute(), router = useRouter()

// ---- what is asked, as the address says ----
const mine = () => /^\/ship(\/|$)/.test(route.path)
const country = ref((props.cc || mallCountry() || 'PH').toUpperCase())
const ask = reactive<ShipAsk>(readAsk(route.query))
const boxOf = (a: ParcelBox): ParcelBox => ({ kg: a.kg, l: a.l, w: a.w, h: a.h })
function go(patch: Partial<ShipAsk>, to = country.value) {
  void router.replace({ path: `/ship/${to.toLowerCase()}`, query: askQuery({ ...ask, ...patch }) })
}
watch(() => route.fullPath, () => {
  if (!mine()) return
  const was = boxOf(ask)
  if (props.cc) country.value = props.cc.toUpperCase()
  Object.assign(ask, readAsk(route.query))
  // another parcel than the one typed: a link, or the way back
  const typed = meant()
  if (!sameBox(was, ask) && (!typed || !sameBox(typed, ask))) own.value = shown()
})
function toggleGoods(g: string) {
  const has = ask.goods.includes(g)
  if (has && ask.goods.length === 1) return
  go({ goods: has ? ask.goods.filter(x => x !== g) : [...ask.goods, g] })
}

// ---- the parcel: a weight tapped, or typed with its size ----
// own is what stands in the boxes; the weight tapped counts while none is typed
const SIDES = ['l', 'w', 'h'] as const
const tap = ref(WEIGHTS.includes(Number(ask.kg) * 1000) ? ask.kg : SHIP_KG)
const shown = (): ParcelBox => ({ ...boxOf(ask), kg: WEIGHTS.includes(Number(ask.kg) * 1000) && wide.value ? '' : ask.kg })
const own = ref<ParcelBox>(shown())
const sizing = ref(false), waiting = ref(false), asked = ref(false)
const parsed = computed(() => parseSize(own.value.kg, own.value.l, own.value.w, own.value.h))
// the parcel the boxes mean, null while they cannot be priced
function meant(): ParcelBox | null {
  const p = parsed.value
  if (p === 'empty') return { kg: tap.value, l: '', w: '', h: '' }
  return typeof p === 'string' ? null : readAsk({ ...p, kg: Number(p.kg) > 0 ? p.kg : tap.value })
}
// what is wrong with them: two sides of three are said only once asked for
const ownErr = computed(() => {
  const p = parsed.value
  return typeof p !== 'string' || p === 'empty' || (p === 'sides' && !asked.value) ? '' : t('jy.h.own_err_' + p, { kg: MAX_KG.toLocaleString(), cm: MAX_SIDE })
})
let timer: ReturnType<typeof setTimeout> | undefined
function apply() {
  clearTimeout(timer); waiting.value = false
  const b = meant()
  if (b && !sameBox(b, ask)) go(b)
}
// priced as it is typed, a moment after the last key
watch(own, () => {
  asked.value = false; clearTimeout(timer)
  const b = meant()
  waiting.value = !!b && !sameBox(b, ask)
  if (waiting.value) timer = setTimeout(apply, 400)
}, { deep: true })
onBeforeUnmount(() => clearTimeout(timer))
// On a phone a weight tapped is the whole parcel; on a computer the sides stand beside it
function tapKg(g: number) {
  tap.value = String(g / 1000)
  own.value = wide.value ? { ...own.value, kg: '' } : { kg: tap.value, l: '', w: '', h: '' }
  apply()
}
const isTapped = (g: number) => Number(ask.kg) * 1000 === g && (wide.value || !ask.l)
const typedOwn = computed(() => !tappedKg(ask))
function openSize() { own.value = boxOf(ask); sizing.value = true }
function seeLines() {
  asked.value = true
  if (meant()) { apply(); sizing.value = false }
}
const clearSize = () => { tap.value = SHIP_KG; own.value = { kg: wide.value ? '' : SHIP_KG, l: '', w: '', h: '' }; apply() }

// ---- the list ----
const list = ref<ShipList | null>(null), error = ref(''), loading = ref(false)
let seq = 0
async function load() {
  const n = ++seq
  loading.value = true; error.value = ''
  const p = new URLSearchParams({ country: country.value, ...askQuery(ask) })
  const at = mallSpot()
  if (at) { p.set('lat', String(at.lat)); p.set('lng', String(at.lng)) }
  try {
    const r = await get<ShipList>(`/ship?${p}`)
    if (n === seq) list.value = r
  } catch (e) { if (n === seq) error.value = (e as Error).message }
  if (n === seq) loading.value = false
}
const offers = computed(() => list.value?.offers ?? [])
const groups = computed(() => groupOffers(offers.value))
const marks = computed(() => shipMarks(offers.value))
const toStore = (slug: string) => (line?: number) => ({ path: storePath(slug), query: storeQuery(ask, line) })
// the ways of sending, the one picked among them though nothing goes that way now
const modes = computed<ShipMode[]>(() => {
  const all = list.value?.modes ?? []
  return !ask.mode || all.some(x => x.mode === ask.mode) ? all : [...all, { mode: ask.mode, lines: 0, days_min: 0, days_max: 0 }]
})
const total = computed(() => modes.value.reduce((n, x) => n + x.lines, 0))
const modeText = (x: ShipMode) => x.lines ? [days(x), ...(x.price != null ? [t('jy.h.from', { price: money(x.price, x.currency) })] : [])] : [t('jy.sh.lines_n', { n: 0 })]
const filtered = computed(() => SHIP_ONLY.some(k => ask[k]))

// ---- the parcel in words, as the server priced it ----
const quote = computed<StoreQuote | null>(() => list.value && meant() ? { ...list.value, quotes: list.value.offers } : null)
const lines = computed(() => offers.value.map(o => o.line))
const sizeLine = computed(() => {
  const l = list.value
  if (!l || !typedOwn.value) return null
  // on a computer the weight and the sides stand in their boxes right above
  const box = [...(wide.value ? [] : [kg(l.weight_g)]), ...(l.sized ? [...(wide.value ? [] : [`${l.l}×${l.w}×${l.h} cm`]), `${t('jy.h.sz_vol')} ${apart(volumeText(l.cc ?? 0), locale.value)}`] : [])].join(' · ')
  if (!l.sized) return { box, says: t('jy.sh.size_tip') }
  const w = sizeWords({ ...l, quotes: l.offers }, lines.value), g = w.groups.filter(x => x.divisor > 0)
  return { box, says: g.length === 1 ? w.says(g[0]) : g.length ? t('jy.sh.vol_differs') : '', heavy: g.length === 1 && g[0].by === 'volume' }
})
const forWhat = computed(() => `${kg(list.value?.weight_g ?? 0)} ${ask.goods.map(goodsText).join(' · ')}`)

// ---- where ----
// a browser without the names in the reader's language gives the code back: the English name then
const region = (code: string, tag: string) => { try { return new Intl.DisplayNames([tag], { type: 'region' }).of(code) ?? code } catch { return code } }
const countryName = (code: string) => { const n = region(code, intlTag()); return n === code ? region(code, 'en') : n }
const countries = computed(() => {
  const l = (list.value?.countries ?? []).map(c => c.code)
  return l.includes(country.value) ? l : [country.value, ...l]
})
const stores = computed(() => list.value?.countries.find(c => c.code === country.value)?.stores ?? 0)
// a country without a check of its own has stores nobody checked: then it is not said
const fair = computed(() => t(offers.value.length && offers.value.every(o => o.checked) ? 'jy.sh.fair' : 'jy.sh.fair_only'))

// ---- the computer's top bar ----
const home = ref<MallHome | null>(null), showLoc = ref(false)
const place = computed(() => mall.loc ? mall.loc.name || t('ml.here') : t('ml.choose_loc'))
const loadHome = () => { if (wide.value) void mallHome().then(h => { home.value = h }).catch(() => null) }
watch([wide, locale], loadHome)

const explaining = ref(false), showRules = ref(false), showSteps = ref(false)
watch(() => [country.value, JSON.stringify(askQuery(ask)), mall.loc?.lat, mall.loc?.lng].join('|'), () => void load())
const title = () => pageTitle(t('jy.sh.title'))
const back = () => { if (window.history.state?.back) router.back(); else void router.push('/') }
onMounted(() => {
  title(); loadHome(); void loadProfile(); void load()
  if (!props.cc) go({})
})
onActivated(title)
</script>

<template>
  <div class="sh-page warm" :class="{ pc: wide }" data-testid="ship-page">
    <MallTop v-if="wide" :name="mallName(home)" :place="place" q="" @search="q => router.push({ path: '/', query: q ? { q } : {} })" @loc="showLoc = true" @brand="router.push('/')" />
    <header v-else class="top">
      <div class="bar">
        <button class="bk" :aria-label="t('back')" data-testid="ship-back" @click="back"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <h1>{{ t('jy.sh.entry') }}</h1>
        <button class="how" data-testid="ship-how-btn" @click="showSteps = true">{{ t('jy.sh.how4') }} <i class="rtl-flip">›</i></button>
      </div>
      <div class="route" :class="{ long: longWords(locale) }">
        <span class="cn">{{ countryName('CN') }}</span><i class="rtl-flip" aria-hidden="true">→</i>
        <label class="dd"><span>{{ countryName(country) }}</span><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
          <select :value="country" :aria-label="t('jy.sh.to')" data-testid="ship-country" @change="go({}, ($event.target as HTMLSelectElement).value)"><option v-for="c in countries" :key="c" :value="c">{{ countryName(c) }}</option></select></label>
        <small v-if="stores"><span>{{ t('jy.sh.stores_n', { n: stores }) }}</span><span>{{ fair }}</span></small>
      </div>
    </header>

    <div class="body">
      <!-- what is asked: the card on a phone, the side of a computer's page -->
      <section class="ask" data-testid="ship-ask">
        <div v-if="wide" class="f">
          <h4>{{ t('jy.sh.to') }}</h4>
          <label class="dd box"><span>{{ countryName('CN') }} <i class="rtl-flip">→</i> {{ countryName(country) }}</span><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
            <select :value="country" :aria-label="t('jy.sh.to')" data-testid="ship-country" @change="go({}, ($event.target as HTMLSelectElement).value)"><option v-for="c in countries" :key="c" :value="c">{{ countryName(c) }}</option></select></label>
        </div>
        <div class="f">
          <h4>{{ t('jy.sh.heavy') }}</h4>
          <div class="kgs">
            <button v-for="g in WEIGHTS" :key="g" type="button" :class="{ on: isTapped(g) }" :aria-pressed="isTapped(g)" data-testid="ship-weight" :data-g="g" @click="tapKg(g)">{{ kg(g) }}</button>
            <button v-if="!wide" type="button" class="own" :class="{ on: typedOwn }" data-testid="ship-size" @click="openSize"><span data-fit>{{ t('jy.h.own') }}</span></button>
          </div>
          <label v-if="wide" class="inp kgi" :class="{ on: own.kg.trim() }"><span>{{ t('jy.h.own_or') }}</span><input v-model="own.kg" inputmode="decimal" autocomplete="off" :aria-label="t('jy.h.own_kg') + ' kg'" data-testid="ship-kg" /><em>kg</em></label>
        </div>
        <div v-if="wide" class="f">
          <h4>{{ t('jy.sh.big') }}</h4>
          <div class="sides"><label v-for="k in SIDES" :key="k" class="inp"><input v-model="own[k]" inputmode="decimal" autocomplete="off" :placeholder="t('jy.h.side_' + k)" :aria-label="t('jy.h.side_' + k) + ' cm'" :data-testid="'ship-' + k" /></label></div>
          <p v-if="ownErr" class="err" data-testid="ship-err">{{ ownErr }}</p>
          <p v-else-if="!ask.l" class="tip">{{ t('jy.sh.size_tip') }}</p>
        </div>
        <div v-if="sizeLine && (!wide || ask.l)" class="size" :class="{ dim: loading || waiting }" data-testid="ship-box">
          <div><span class="ltr">{{ sizeLine.box }}</span><button type="button" @click="wide ? clearSize() : openSize()">{{ wide ? t('jy.sh.clear') : t('jy.sh.change') }}</button></div>
          <p v-if="sizeLine.says" :class="{ hv: sizeLine.heavy }" data-testid="ship-box-says">{{ sizeLine.says }}</p>
        </div>
        <div class="f">
          <h4>{{ t('jy.sh.what') }}<button v-if="wide && list" type="button" data-testid="ship-rules" @click="showRules = true">{{ t('jy.r.title') }} <i class="rtl-flip">›</i></button></h4>
          <div class="gds"><button v-for="g in SHIP_GOODS" :key="g" type="button" :class="{ on: ask.goods.includes(g) }" :aria-pressed="ask.goods.includes(g)" :data-goods="g" @click="toggleGoods(g)">{{ goodsText(g) }}</button></div>
        </div>
        <div v-if="wide" class="f only">
          <h4>{{ t('jy.sh.only') }}</h4>
          <label v-for="k in SHIP_ONLY" :key="k"><input type="checkbox" :checked="ask[k]" :data-filter="k" @change="go({ [k]: !ask[k] })" />{{ t(k === 'pickup' ? 'jy.sh.f_point' : 'jy.sh.f_' + k) }}</label>
        </div>
      </section>

      <main>
        <div v-if="wide" class="ph">
          <h1>{{ t('jy.sh.entry') }}</h1><span v-if="stores">{{ t('jy.sh.stores_n', { n: stores }) }} · {{ fair }}</span>
          <button data-testid="ship-how-btn" @click="showSteps = true">{{ t('jy.sh.how4') }} <i class="rtl-flip">›</i></button>
        </div>
        <div class="bars">
          <nav class="modes" :class="{ long: longWords(locale) }" role="tablist">
            <button role="tab" :class="{ on: !ask.mode }" :aria-selected="!ask.mode" data-mode="all" @click="go({ mode: '' })"><b>{{ t('jy.sh.all') }}</b><small>{{ list ? t('jy.sh.lines_n', { n: total }) : ' ' }}</small></button>
            <button v-for="x in modes" :key="x.mode" role="tab" :class="{ on: ask.mode === x.mode }" :aria-selected="ask.mode === x.mode" :data-mode="x.mode" @click="go({ mode: x.mode })"><b><LineIcon :mode="x.mode" bare />{{ t('jy.m.' + x.mode) }}</b><small><span v-for="s in modeText(x)" :key="s">{{ s }}</span></small></button>
          </nav>
          <div class="tools">
            <button v-for="x in SHIP_SORTS" :key="x" class="so" :class="{ on: ask.sort === x }" :data-sort="x || 'best'" @click="go({ sort: x })">{{ t('jy.sh.sort_' + (x || 'best')) }}</button>
            <button class="why" :aria-label="t('jy.sh.why')" data-testid="ship-why" @click="explaining = true">?</button>
            <span v-if="!wide" class="sws"><button v-for="k in (['tax', 'door'] as const)" :key="k" class="swi" :class="{ on: ask[k] }" :aria-pressed="ask[k]" :data-filter="k" @click="go({ [k]: !ask[k] })">{{ t('jy.sh.f_' + k) }}</button></span>
          </div>
        </div>

        <div v-if="error" class="banner bad">{{ error }} <button class="btn link" @click="load">{{ t('retry') }}</button></div>
        <div v-if="!list && !error" class="list"><div v-for="i in 2" :key="i" class="skel"></div></div>
        <div v-else-if="list && !groups.length" class="none" data-testid="ship-none"><span>📦</span><p>{{ t('jy.sh.none') }}</p>
          <button v-if="filtered || (ask.mode && total)" class="btn" data-testid="ship-clear" @click="go({ mode: '', tax: false, door: false, pickup: false })">{{ t('ml.clear_filters') }}</button></div>
        <template v-else-if="list">
          <div v-if="wide" class="th"><span></span><span>{{ t('jy.h.th_line') }}</span><span>{{ t('jy.sh.sort_days') }}</span><span>{{ t('jy.sh.th_next') }}</span><span>{{ t('jy.sh.th_get') }}</span><span>{{ forWhat }}</span></div>
          <div class="list" :class="{ dim: loading }">
            <ShipStore v-for="g in groups" :key="g.slug" :g="g" :marks="marks" :weight="list.weight_g" :to="toStore(g.slug)" :pc="wide" />
          </div>
          <p class="foot">{{ t('jy.sh.est_note') }}</p>
        </template>
        <button v-if="list && !wide" class="rl-btn" data-testid="ship-rules" @click="showRules = true">{{ t('jy.sh.rules_btn', { country: countryName(list.country) }) }} <i class="rtl-flip">›</i></button>
      </main>
    </div>
    <CustomerTabs active="home" class="mtabs" />
    <MallLocation v-if="showLoc" @close="showLoc = false" />

    <!-- the parcel, typed (a phone) -->
    <div v-if="sizing && !wide" class="sheet-mask" @click.self="sizing = false">
      <form class="sheet" data-testid="ship-size-sheet" @submit.prevent="seeLines">
        <div class="sheet-head row between"><b>{{ t('jy.h.own_title') }}</b><button type="button" class="btn link" :aria-label="t('close')" @click="sizing = false">×</button></div>
        <div class="sheet-body own-body">
          <div class="f4">
            <label><span>{{ t('jy.h.own_kg') }} kg</span><input v-model="own.kg" inputmode="decimal" autocomplete="off" :placeholder="tap" data-testid="ship-kg" /></label>
            <label v-for="k in SIDES" :key="k"><span>{{ t('jy.h.side_' + k) }} cm</span><input v-model="own[k]" inputmode="decimal" autocomplete="off" :data-testid="'ship-' + k" /></label>
          </div>
          <p v-if="ownErr" class="err" data-testid="ship-err">{{ ownErr }}</p>
          <ParcelSizeCard :quote="quote" :lines="lines" :busy="loading || waiting" />
        </div>
        <div class="sheet-foot two"><button type="button" class="btn" data-testid="ship-size-clear" @click="clearSize">{{ t('jy.sh.clear') }}</button>
          <button class="btn primary" data-testid="ship-size-ok">{{ t('jy.sh.see_n', { n: offers.length }) }}</button></div>
      </form>
    </div>

    <!-- four steps, for a first timer -->
    <div v-if="showSteps" class="sheet-mask" @click.self="showSteps = false">
      <div class="sheet" data-testid="ship-steps-sheet">
        <div class="sheet-head"><b>{{ t('jy.h.steps') }}</b></div>
        <div class="sheet-body"><ParcelSteps :last="t('jy.h.s4d_both')" /></div>
        <div class="sheet-foot"><button class="btn primary block" @click="showSteps = false">{{ t('jy.sh.ok') }}</button></div>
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
  </div>
</template>

<style scoped>
.sh-page { min-height: 100vh; padding-bottom: calc(var(--tabbar-h) + env(safe-area-inset-bottom) + 16px); }
.sh-page button { font: inherit; }
.top { background: var(--red-bg); color: #fff; padding: 8px 12px 34px; }
.bar { display: flex; align-items: center; gap: 2px; min-width: 0; }
.bar h1 { flex: none; max-width: 70%; overflow: hidden; text-overflow: ellipsis; }
.bk { border: 0; background: none; color: #fff; width: 32px; height: 32px; margin-inline-start: -8px; display: grid; place-items: center; cursor: pointer; padding: 0; flex: none; }
.bk svg { display: block; }
[dir=rtl] .bk svg { transform: scaleX(-1); }
.bar h1 { font-size: 17px; font-weight: 600; margin: 0; white-space: nowrap; }
.sh-page .how { margin-inline-start: auto; border: 0; background: none; color: var(--gold); font-size: 13px; cursor: pointer; padding: 4px 0 4px 10px; text-align: end; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[dir=rtl] .sh-page .how { padding: 4px 10px 4px 0; }
.how i, .rl-btn i, .ph i, .f h4 i { font-style: normal; }
.route { display: flex; align-items: center; gap: 10px; margin-top: 6px; padding: 0 2px; min-width: 0; }
.route .cn, .route .dd > span { font-size: 20px; font-weight: 700; line-height: 1.25; }
.route > i { font-style: normal; color: var(--gold); font-size: 18px; }
.dd { position: relative; display: inline-flex; align-items: center; gap: 4px; cursor: pointer; min-width: 0; }
.dd svg { flex: none; }
.dd select { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: pointer; font-size: 16px; }
.dd:focus-within { outline: 2px solid var(--gold); outline-offset: 3px; border-radius: 4px; }
.route .dd { border-bottom: 1.5px dashed rgba(244, 207, 115, .8); }
.route small { margin-inline-start: auto; display: grid; justify-items: end; text-align: end; font-size: 12px; line-height: 1.35; opacity: .9; min-width: 0; }
.route.long { flex-wrap: wrap; row-gap: 5px; }
.route.long small { flex: 1 0 100%; display: block; text-align: start; }
.route.long small span + span::before { content: ' · '; }

.body { padding: 0 12px; }
.ask { margin-top: -22px; background: var(--paper); border-radius: 14px; padding: 12px; box-shadow: 0 4px 14px rgba(90, 40, 15, .12); display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; position: relative; }
.f { display: flex; align-items: center; gap: 8px; min-width: 0; }
.f h4 { flex: none; margin: 0; max-width: 72px; font-size: 12.5px; font-weight: 400; color: var(--muted); line-height: 1.25; }
.kgs { flex: 1; min-width: 0; display: flex; gap: 5px; }
.kgs button { flex: 1; min-width: 0; border: 1px solid #e2cfb2; background: #fff; border-radius: 9px; padding: 6px 0; font-size: 13px; font-weight: 600; color: var(--ink); white-space: nowrap; cursor: pointer; direction: ltr; unicode-bidi: isolate; }
.kgs .own { flex: .35 1 auto; border-style: dashed; font-weight: 500; color: var(--muted); padding: 6px 5px; overflow: hidden; direction: inherit; }
.kgs .own span { display: block; overflow: hidden; text-overflow: ellipsis; }
.kgs .on { background: var(--red); border: 1px solid var(--red); color: #fff; font-weight: 600; }
/* one line: the kinds go sideways where a language runs long */
.gds { flex: 1; min-width: 0; display: flex; gap: 5px; overflow-x: auto; scrollbar-width: none; margin-inline-end: -12px; padding-inline-end: 12px; }
.gds::-webkit-scrollbar { display: none; }
.gds button { flex: none; border: 1px solid #e2cfb2; background: #fff; color: var(--ink); border-radius: 999px; padding: 4px 10px; font-size: 12.5px; white-space: nowrap; cursor: pointer; }
.gds .on { background: var(--gold); border-color: var(--gold); font-weight: 600; }
.size { background: #fdf5e4; border-radius: 10px; padding: 8px 10px; font-size: 12.5px; display: grid; gap: 2px; transition: opacity .15s; }
.size.dim, .list.dim { opacity: .6; }
.size > div { display: flex; align-items: baseline; gap: 10px; justify-content: space-between; }
.size button { flex: none; border: 0; background: none; color: var(--red); padding: 0; cursor: pointer; }
.size p { margin: 0; color: #7a5a2e; }
.size p.hv { color: var(--red); font-weight: 600; }
.ltr { direction: ltr; unicode-bidi: isolate; }
.err { margin: 0; font-size: 12.5px; color: var(--bad, #c0392b); }
.tip { margin: 0; font-size: 12px; color: var(--muted); }

main { min-width: 0; display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); padding-top: 10px; }
.bars { display: grid; gap: 8px; grid-template-columns: minmax(0, 1fr); }
.modes { display: flex; background: #f1e7d8; border-radius: 12px; padding: 3px; overflow-x: auto; scrollbar-width: none; }
.modes::-webkit-scrollbar { display: none; }
.modes button { flex: 1.14 1 0; min-width: 84px; border: 0; background: none; border-radius: 10px; padding: 6px 6px; display: grid; justify-items: center; align-content: center; cursor: pointer; color: var(--muted); line-height: 1.35; }
.modes button:first-child { flex-grow: .72; min-width: 70px; }
.modes b { font-size: 13.5px; font-weight: 600; display: inline-flex; align-items: center; gap: 4px; }
.modes small { font-size: 11.5px; text-align: center; }
.modes small span { display: inline-block; white-space: nowrap; }
.modes small span + span::before { content: '·'; margin: 0 .3em; }
/* long words may go on two lines: no dot to hang at the start of the second */
.modes.long small { display: flex; flex-wrap: wrap; justify-content: center; column-gap: .7em; }
.modes.long small span + span::before { content: none; }
.modes .on { background: #fff; color: var(--red); box-shadow: 0 1px 4px rgba(90, 40, 15, .1); }
.tools { display: flex; align-items: center; gap: 14px; margin: 0 -12px; padding: 1px 12px; overflow-x: auto; scrollbar-width: none; white-space: nowrap; }
.tools::-webkit-scrollbar { display: none; }
.so { flex: none; border: 0; background: none; padding: 5px 0; font-size: 13.5px !important; color: var(--muted); cursor: pointer; }
.so.on { color: var(--red); font-weight: 700 !important; }
.why { flex: none; width: 20px; height: 20px; padding: 0; border-radius: 50%; border: 1px solid #d0bda3; background: none; font-size: 11px !important; color: var(--muted); cursor: pointer; margin-inline-start: -6px; display: grid; place-items: center; }
.sws { display: flex; gap: 6px; margin-inline-start: auto; }
.swi { flex: none; border: 1px solid #e2cfb2; background: #fff; color: var(--ink); border-radius: 999px; padding: 4px 11px; font-size: 12.5px !important; cursor: pointer; }
.swi.on { background: #fdecea; border-color: var(--red); color: var(--red); font-weight: 600 !important; }
.list { display: grid; gap: 10px; grid-template-columns: minmax(0, 1fr); align-items: start; transition: opacity .15s; }
.skel { height: 210px; border-radius: 14px; background: var(--paper); border: 1px solid var(--line); }
.none { text-align: center; padding: 34px 12px; display: grid; gap: 10px; justify-items: center; }
.none span { font-size: 44px; line-height: 1; }
.none p { margin: 0; color: var(--muted); }
.foot { margin: 0; padding: 0 4px; font-size: 12px; line-height: 1.5; color: var(--muted); }
.rl-btn { border: 0; background: none; color: var(--red); font-size: 13px !important; padding: 4px; cursor: pointer; justify-self: start; text-align: start; }

/* the sheets */
.own-body { display: grid; gap: 12px; }
.f4 { display: grid; grid-template-columns: 1.1fr 1fr 1fr 1fr; gap: 8px; align-items: end; }
.f4 label { display: grid; gap: 3px; font-size: 12px; color: var(--muted); min-width: 0; }
.f4 input { width: 100%; min-width: 0; border: 1px solid #e2cfb2; border-radius: 9px; background: #fff; padding: 8px 10px; font-size: 16px; font-weight: 600; color: var(--ink); }
.two { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 10px; }
.why-list { display: grid; gap: 8px; }
.why-list p { margin: 2px 0 0; }
.rl { padding: 3px 0; }
.sub { display: block; margin-top: 12px; }
.tg { font-size: 12px; padding: 2px 8px; border-radius: 6px; background: #f3ece2; }
.tg.warn { background: #fdf0e0; color: #a15c07; }
.tg.bad { background: #fde8e6; color: var(--red); }

/* an iPad held upright: the phone's page, two stores beside one another */
@media (min-width: 768px) {
  .sh-page { padding-bottom: 32px; }
  .mtabs { display: none; }
  .f h4 { max-width: none; }
  .gds { flex-wrap: wrap; }
  .kgs { max-width: 520px; }
  .list { grid-template-columns: repeat(auto-fill, minmax(min(100%, 340px), 1fr)); }
}

@media (min-width: 768px) and (max-width: 1023px) {
  .top { padding-inline: max(20px, calc((100% - 960px) / 2)); }
  .body { max-width: 984px; margin: 0 auto; padding: 0 20px; }
}

/* a computer: as wide as every page (pageWidth.css), what is asked on the left, the table on the right */
.pc .body { max-width: var(--page-max); margin: 0 auto; padding: 20px var(--page-pad) 0; display: grid; grid-template-columns: 264px minmax(0, 1fr); gap: 22px; align-items: start; }
.pc .ask { margin: 0; padding: 16px; gap: 16px; border: 1px solid var(--line); box-shadow: none; position: sticky; top: 16px; max-height: calc(100vh - 32px); overflow-y: auto; }
.pc .f { display: grid; grid-template-columns: minmax(0, 1fr); gap: 7px; }
.pc .f h4 { font-size: 13px; font-weight: 600; display: flex; align-items: baseline; justify-content: space-between; gap: 8px; max-width: none; }
.pc .f h4 button { border: 0; background: none; color: var(--red); font-size: 13px; padding: 0; cursor: pointer; text-align: end; }
.dd.box { justify-content: space-between; border: 1px solid #e2cfb2; background: #fff; border-radius: 9px; padding: 9px 12px; font-weight: 600; }
.dd.box i { font-style: normal; }
.pc .kgs { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; max-width: none; }
.pc .kgs button { padding: 8px 0; }
.inp { display: flex; align-items: center; gap: 6px; min-width: 0; border: 1px solid #e2cfb2; background: #fff; border-radius: 9px; padding: 0 10px; }
.inp:focus-within, .inp.on { border-color: var(--red); }
.inp span { flex: none; font-size: 12.5px; color: var(--muted); }
.inp em { font-style: normal; font-size: 12.5px; color: var(--muted); }
.inp input { flex: 1; width: 100%; min-width: 0; border: 0; background: none; padding: 8px 0; outline: none; font-size: 14px; font-weight: 600; color: var(--ink); }
.inp input::placeholder { font-weight: 400; color: var(--muted); }
.kgi input { text-align: end; }
.sides { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; }
.sides input { text-align: center; }
.pc .gds { flex-wrap: wrap; margin: 0; padding: 0; overflow: visible; }
.only label { display: flex; align-items: center; gap: 9px; font-size: 14px; cursor: pointer; }
.only input { width: 16px; height: 16px; accent-color: var(--red); margin: 0; }
.pc main { padding-top: 0; gap: 12px; --ship-cols: 36px minmax(0, 1.75fr) minmax(0, 1fr) minmax(0, 1.05fr) minmax(0, 1.15fr) minmax(112px, .9fr); }
.ph { display: flex; align-items: baseline; gap: 14px; flex-wrap: wrap; }
.ph h1 { font-size: 22px; margin: 0; }
.ph span { font-size: 13.5px; color: var(--muted); }
.ph button { margin-inline-start: auto; border: 0; background: none; color: var(--red); font-weight: 600; cursor: pointer; padding: 0; }
.pc .bars { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px 20px; }
.pc .modes { flex: 0 1 540px; }
.pc .tools { margin: 0; padding: 0; }
.th { display: grid; grid-template-columns: var(--ship-cols); gap: 14px; padding: 2px 19px 0; font-size: 12.5px; color: var(--muted); align-items: end; }
.th > :last-child { text-align: end; }
.pc .list { grid-template-columns: minmax(0, 1fr); gap: 14px; }
</style>
