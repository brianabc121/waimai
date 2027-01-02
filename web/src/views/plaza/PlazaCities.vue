<script setup lang="ts">
// Choosing the city of the plaza (docs/FEED_PLAZA_DESIGN.md §10.3). Since
// 2027-01-02 not a page of its own any more (docs/PLAZA_RADIUS_DESIGN.md
// §14.4, 效果图 plaza-cities-screens): on a computer it opens under the city's
// button, on a phone and an iPad held upright it comes up from below. What is
// looked at is on top, in the red of the customer's pages; under it the
// countries, their provinces and the cities side by side, or what the search
// found. Only a press on a city chooses. It only looks there: the
// marketplace's place stays as it is.
import { computed, nextTick, onBeforeUnmount, onDeactivated, onMounted, ref } from 'vue'
import { holdPage } from '../../holdPage'
import { intlTag, t } from '../../i18n'
import { marked } from '../../marked.ts'
import { seenAs, type PlazaCity, type PlazaCityList } from '../../plaza'
import { wide } from '../../wide'
import { fold, pickFind, pickOf, pickTree, type PickCity } from './cityPick'

const props = defineProps<{ list: PlazaCityList; chosen: number }>()
const emit = defineEmits<{ pick: [c: PlazaCity]; close: [] }>()

// short: 香港, not 中国香港特别行政区; the English ones are only searched
function names(lang: string, style: 'short' | 'long') {
  const r = (() => { try { return new Intl.DisplayNames([lang], { type: 'region', style }) } catch { return null } })()
  return (cc: string) => { try { return r?.of(cc) ?? cc } catch { return cc } }
}
const own = names(intlTag(), 'short'), english = names('en', 'long')
// a browser without the names in this language (Chrome has none in Burmese) gives the code back
const countryName = (cc: string) => { const n = own(cc); return n === cc ? english(cc) : n }

const seen = computed(() => {
  const c = props.list.countries.flatMap(x => x.cities).find(x => x.id === props.chosen) ?? (props.list.current?.id === props.chosen ? props.list.current : null)
  return c && seenAs(c, props.list)
})
const tree = pickTree(props.list, countryName, props.list.current?.country ?? seen.value?.country)
const now = computed(() => pickOf(tree, seen.value))
// where the customer is, when their position says it
const here = computed(() => {
  const c = props.list.current, s = props.list.here
  return c && s ? pickOf(tree, { ...c, name: s.name, spot: s })?.city ?? null : null
})
const isHere = computed(() => !!here.value && !!now.value?.tick && now.value.city.key === here.value.key)
const path = (c: PickCity) => c.province === c.country ? [c.country] : [c.country, c.province]

// ---- the three columns ----
const start = now.value?.city ?? here.value ?? tree[0]?.provinces[0]?.cities[0]
const cc = ref(start?.plaza.country ?? ''), prov = ref(start?.province ?? '')
const country = computed(() => tree.find(c => c.code === cc.value) ?? tree[0])
const province = computed(() => country.value?.provinces.find(p => p.name === prov.value) ?? country.value?.provinces[0])
function toCountry(code: string) { cc.value = code; prov.value = '' }
// with one province in all, a card says that more will come
const few = tree.length === 1 && tree[0].provinces.length === 1
// what the country's rules keep from customers (the same for all its cities)
const rule = computed(() => {
  const c = province.value?.cities.find(x => x.open)?.plaza
  return !c ? '' : c.mode === 'stores' ? t('pz.only_stores') : c.phone ? t('pz.phone_only', { prefix: c.phone }) : ''
})
const km = computed(() => {
  const at = now.value?.city
  return (at && at.province === province.value?.name ? at : province.value?.cities[0])?.plaza.radius_km
})

// ---- the search ----
const q = ref('')
const hits = computed(() => pickFind(tree, q.value, english))
const searching = computed(() => !!q.value.trim())
function first() { const c = hits.value.find(x => x.open); if (c) pick(c) }

function pick(c: PickCity) { if (c.open) emit('pick', { ...c.plaza, name: c.name, spot: c.spot }) }

// ---- opening and closing ----
const root = ref<HTMLElement | null>(null), box = ref<HTMLElement | null>(null), find = ref<HTMLInputElement | null>(null)
const close = () => emit('close')
// the button it opened under, on a computer: pressed again it closes
const button = () => root.value?.closest('.pzt-where')?.querySelector<HTMLElement>('button') ?? null
const within = (e: Event, el: HTMLElement | null) => !!el && e.target instanceof Node && el.contains(e.target)
const away = (e: Event) => { if (!within(e, box.value) && !(wide.value && within(e, button()))) close() }
const again = (e: Event) => { if (wide.value && within(e, button())) { e.stopPropagation(); close() } }
const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.stopPropagation(); close() } }
let letGo = () => {}, was: Element | null = null
onMounted(async () => {
  was = document.activeElement
  document.addEventListener('pointerdown', away, true)
  document.addEventListener('click', again, true)
  document.addEventListener('keydown', key, true)
  if (!wide.value) letGo = holdPage()
  await nextTick()
  // typing at once on a computer; on a phone the keyboard would cover the list
  if (wide.value) find.value?.focus({ preventScroll: true }); else box.value?.focus({ preventScroll: true })
  // what is chosen is in sight in a long column
  for (const col of root.value?.querySelectorAll<HTMLElement>('.cz-col') ?? []) {
    const on = col.querySelector<HTMLElement>('.on')
    if (on && on.offsetTop + on.offsetHeight > col.clientHeight) col.scrollTop = on.offsetTop - col.clientHeight / 2
  }
})
onDeactivated(close)
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', away, true)
  document.removeEventListener('click', again, true)
  document.removeEventListener('keydown', key, true)
  letGo()
  // not where a press elsewhere put it
  if (root.value?.contains(document.activeElement) && was instanceof HTMLElement && was.isConnected) was.focus({ preventScroll: true })
})
// the sheet of a phone pulled down by its red top goes away
const pull = ref(0)
let from = -1
function grab(e: PointerEvent) {
  if (wide.value || (e.target as Element).closest('button, input')) return
  from = e.clientY
  ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
}
function drag(e: PointerEvent) { if (from >= 0) pull.value = Math.max(0, e.clientY - from) }
function drop() { if (from >= 0 && pull.value > 90) close(); from = -1; pull.value = 0 }
// the number in "3 家店" stands out in what the search found
const storesIn = (n: number) => marked(t('pz.stores_n', { n }), String(n))
</script>

<template>
  <div ref="root" class="cz-in" :class="wide ? 'cz-pop' : 'cz-sheet'">
    <i v-if="wide" class="cz-tip" />
    <section ref="box" class="cz" role="dialog" :aria-modal="!wide" :aria-label="t('pz.cities')" tabindex="-1" data-testid="plaza-cities"
      :style="pull ? { transform: `translateY(${pull}px)`, transition: 'none' } : undefined">
      <header class="cz-top" @pointerdown="grab" @pointermove="drag" @pointerup="drop" @pointercancel="drop">
        <svg v-if="wide || !searching" class="cz-sky" :class="{ mid: wide && here && !isHere }" viewBox="0 0 250 84" width="215" height="72" fill="currentColor" aria-hidden="true">
          <path d="M0 84V60h14V46h16v38zM34 84V34l9-6 9 6v50zM56 84V52h18v32zM78 84V24h6V12h3V2h2v10h3v12h6v60zM102 84V44h16V36h8v48zM130 84V20c0-6 20-6 20 0v64zM154 84V50h16v34zM174 84V30l18-10v64zM196 84V56h16v28zM216 84V40h6v-8h8v8h6v44zM240 84V58h10v26z" opacity=".55" />
          <path d="M40 40v40M46 40v40M84 30v50M92 30v50M136 26v54M144 26v54M181 32v48M187 32v48M223 46v34M229 46v34" stroke="currentColor" stroke-width="1.6" stroke-dasharray="2.4 4" opacity=".9" /></svg>
        <i v-if="!wide" class="cz-grab" />
        <div class="cz-h">
          <b>{{ t('pz.cities') }}</b>
          <label class="cz-find" :class="{ on: searching }">
            <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5" /><path d="m15.5 15.5 5 5" /></svg>
            <input ref="find" v-model="q" type="search" enterkeyhint="search" maxlength="60" autocomplete="off" :placeholder="t('pzc.find')" :aria-label="t('pzc.find')" data-testid="cities-search" @keydown.enter.prevent="first" />
            <button v-if="q" type="button" class="cz-clr" :aria-label="t('clear')" data-testid="cities-clear" @click="q = ''; find?.focus()"><svg viewBox="0 0 24 24" width="9" height="9" fill="none" stroke="currentColor" stroke-width="4" stroke-linecap="round"><path d="M5 5l14 14M19 5 5 19" /></svg></button></label>
          <button type="button" class="cz-x" :aria-label="t('fd.close')" data-testid="cities-close" @click="close">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
        </div>
        <div v-if="wide || !searching" class="cz-mid">
          <div class="cz-now" data-testid="cities-now">
            <template v-if="seen">
              <small>{{ now ? t('pzc.now', { path: path(now.city).join(' / ') }) : countryName(seen.country) }}</small>
              <div><b><bdi>{{ seen.name }}</bdi></b>
                <span v-if="isHere" class="cz-tag" data-testid="cities-here"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>{{ t('pzc.here') }}</span></div>
            </template>
            <div v-else><b>{{ t('pz.choose_city') }}</b></div>
          </div>
          <button v-if="here?.open && !isHere" type="button" class="cz-back" data-testid="cities-back" @click="pick(here)">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>{{ t('pzc.back', { city: here.name }) }}</button>
        </div>
      </header>

      <div v-if="searching" class="cz-hits" data-testid="cities-hits">
        <p v-if="!hits.length" class="cz-none" data-testid="cities-none">{{ t('pzc.none', { q: q.trim() }) }}</p>
        <button v-for="c in hits" :key="c.key" type="button" class="cz-c" :class="{ on: now?.tick && c.key === now.city.key }" :disabled="!c.open" data-testid="city" :data-id="c.plaza.id" :data-city="c.spot.city" @click="pick(c)">
          <span><b><bdi><template v-for="(p, i) in marked(c.name, q, fold)" :key="i"><mark v-if="p.on">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template></bdi></b>
            <small><template v-for="(n, k) in path(c)" :key="k"><template v-if="k"> / </template><template v-for="(p, i) in marked(n, q, fold)" :key="i"><mark v-if="p.on">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template></template></small></span>
          <em v-if="c.open"><template v-for="(p, i) in storesIn(c.stores)" :key="i"><b v-if="p.on">{{ p.text }}</b><template v-else>{{ p.text }}</template></template></em>
          <em v-else>{{ t('pz.soon') }}</em>
        </button>
      </div>
      <p v-else-if="!tree.length" class="cz-none cz-empty">{{ t('pz.no_cities') }}</p>
      <div v-else class="cz-cols">
        <div class="cz-col k1"><h4>{{ t('pzc.country') }}</h4>
          <button v-for="c in tree" :key="c.code" type="button" class="cz-i" :class="{ on: c.code === country?.code }" :aria-pressed="c.code === country?.code" data-testid="city-country" :data-cc="c.code" @click="toCountry(c.code)"><span>{{ c.name }}</span><small>{{ c.cities }}</small></button>
        </div>
        <div class="cz-col k2"><h4>{{ t('pzc.province') }}</h4>
          <button v-for="p in country?.provinces" :key="p.name" type="button" class="cz-i" :class="{ on: p === province }" :aria-pressed="p === province" data-testid="city-province" :data-name="p.name" @click="prov = p.name"><span>{{ p.name }}</span><small>{{ p.cities.length }}</small></button>
        </div>
        <div class="cz-col k3"><h4>{{ t('pzc.city') }}<small v-if="rule">{{ rule }}</small></h4>
          <div class="cz-g">
            <button v-for="c in province?.cities" :key="c.key" type="button" class="cz-c" :class="{ on: now?.tick && c.key === now.city.key }" :disabled="!c.open" data-testid="city" :data-id="c.plaza.id" :data-city="c.spot.city" @click="pick(c)">
              <span><b><bdi>{{ c.name }}</bdi></b>
                <small v-if="!c.open">{{ t('pz.soon') }}</small>
                <small v-else-if="c.key === here?.key && !isHere" class="me">{{ t('pzc.here') }} · {{ t('pz.stores_n', { n: c.stores }) }}</small>
                <small v-else>{{ t('pz.stores_n', { n: c.stores }) }}</small></span>
              <i v-if="now?.tick && c.key === now.city.key" class="ok"><svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.5 4.5 4.5L19 7.5" /></svg></i>
            </button>
            <div v-if="few" class="cz-c more"><span><b>{{ t('pzc.more') }}</b><small>{{ t('pzc.more_note') }}</small></span></div>
          </div>
        </div>
      </div>
      <footer v-if="km && !searching" class="cz-foot"><svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 7.6v.1" /></svg><span>{{ t('pzc.foot', { km }) }}</span></footer>
    </section>
  </div>
</template>

<style scoped>
.cz { --cream: #fbf3e5; display: flex; flex-direction: column; overflow: hidden; background: var(--cream); color: var(--ink); font-size: 14px; font-weight: 400; line-height: 1.45; text-align: start; outline: none; }
.cz button { min-height: 0; font: inherit; color: inherit; cursor: pointer; }
.cz svg { flex: none; }
/* a computer: under the city's button */
.cz-pop { position: absolute; top: calc(100% + 11px); inset-inline-start: 0; z-index: 46; width: min(690px, calc(100vw - 48px)); animation: cz-in .14s ease-out; }
.cz-pop .cz { border-radius: 18px; box-shadow: 0 18px 48px rgba(70, 25, 10, .34), 0 0 0 1px rgba(143, 37, 27, .25); }
.cz-tip { position: absolute; top: -6px; inset-inline-start: 46px; width: 16px; height: 16px; background: #94281d; transform: rotate(45deg); border-radius: 3px 0 0 0; }
@keyframes cz-in { from { opacity: 0; transform: translateY(-6px); } }
/* a phone: up from below, over the helper's button */
.cz-sheet { position: fixed; inset: 0; z-index: 93; display: flex; align-items: flex-end; justify-content: center; background: rgba(40, 16, 8, .5); animation: cz-dim .2s ease-out; }
.cz-sheet .cz { width: 100%; max-width: 680px; height: min(85vh, 760px); height: min(85dvh, 760px); border-radius: 22px 22px 0 0; animation: cz-up .24s cubic-bezier(.2, .8, .3, 1); transition: transform .2s; }
@keyframes cz-dim { from { background: rgba(40, 16, 8, 0); } }
@keyframes cz-up { from { transform: translateY(60%); } }
@media (prefers-reduced-motion: reduce) { .cz-pop, .cz-sheet, .cz-sheet .cz { animation: none; } }
/* the red top, a gold line under it */
.cz-top { position: relative; flex: none; display: grid; gap: 14px; padding: 16px 18px 18px; background: var(--red-bg); color: #fff; }
.cz-top::after { content: ""; position: absolute; inset-inline: 0; bottom: 0; height: 3px; background: linear-gradient(90deg, #f4cf73, #d9a441 50%, #f4cf73); }
.cz-sheet .cz-top { padding: 9px 16px 17px; touch-action: none; }
.cz-grab { width: 38px; height: 4px; margin: 0 auto -6px; border-radius: 2px; background: rgba(255, 246, 227, .45); }
.cz-sky { position: absolute; inset-inline-end: 0; bottom: 3px; color: #f4cf73; opacity: .34; pointer-events: none; -webkit-mask-image: linear-gradient(90deg, transparent, #000 38%); mask-image: linear-gradient(90deg, transparent, #000 38%); }
.cz-sky.mid { inset-inline-end: 205px; -webkit-mask-image: linear-gradient(90deg, transparent, #000 30%, #000 75%, transparent); mask-image: linear-gradient(90deg, transparent, #000 30%, #000 75%, transparent); }
[dir="rtl"] .cz-sky { transform: scaleX(-1); }
.cz-h { position: relative; display: flex; align-items: center; justify-content: space-between; gap: 12px 14px; }
.cz-h > b { min-width: 0; font-size: 17px; font-weight: 700; letter-spacing: .5px; }
.cz-find { flex: 0 1 270px; min-width: 0; margin-inline-start: auto; display: flex; align-items: center; gap: 8px; height: 38px; padding: 0 14px; border-radius: 999px; background: #fffaf2; color: #8d7868; cursor: text; }
.cz-find:focus-within { box-shadow: 0 0 0 1px rgba(244, 207, 115, .7); }
.cz-find.on { box-shadow: 0 0 0 2px #f4cf73; }
.cz-find.on svg { color: var(--red); }
.cz-find input { flex: 1; width: auto; min-width: 0; height: 100%; padding: 0; border: 0; outline: none; background: none; color: var(--ink); font: inherit; -webkit-appearance: none; appearance: none; }
.cz-find input::-webkit-search-cancel-button { -webkit-appearance: none; appearance: none; }
.cz .cz-clr { flex: none; width: 17px; height: 17px; display: grid; place-items: center; padding: 0; border: 0; border-radius: 50%; background: #b5a394; color: #fffaf2; position: relative; }
.cz-clr::after { content: ""; position: absolute; inset: -11px -12px; }
.cz .cz-find.on .cz-clr svg { color: inherit; }
.cz-find input::placeholder { color: #8d7868; }
.cz-sheet .cz-h { flex-wrap: wrap; }
.cz-sheet .cz-h > b { flex: 1; }
.cz-sheet .cz-find { order: 1; flex: 1 0 100%; margin: 0; height: 42px; }
.cz-sheet .cz-find input { font-size: 16px; }
.cz .cz-x { flex: none; width: 30px; height: 30px; display: grid; place-items: center; padding: 0; border: 0; border-radius: 50%; background: rgba(255, 246, 227, .16); color: #fff; }
.cz .cz-x:hover { background: rgba(255, 246, 227, .28); }
.cz-mid { position: relative; display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 10px 12px; }
.cz-now { display: grid; gap: 3px; justify-items: start; min-width: 0; }
.cz-now small { color: #f6d98e; font-size: 13px; }
.cz-now > div { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; }
.cz-now b { font-size: 27px; font-weight: 800; line-height: 1.2; overflow-wrap: anywhere; }
.cz-tag, .cz .cz-back { display: inline-flex; align-items: center; border-radius: 999px; background: linear-gradient(180deg, #fbe2a0, #f0c462); color: #7c2016; font-weight: 700; }
.cz-tag { gap: 3px; padding: 5px 9px 5px 7px; font-size: 12px; line-height: 1; }
.cz .cz-back { gap: 5px; min-height: 32px; padding: 4px 13px 4px 9px; border: 0; font-size: 14px; line-height: 1.3; text-align: start; }
.cz .cz-back:hover { background: linear-gradient(180deg, #fdeab4, #f4cd72); }
.cz-sheet .cz-mid { flex-direction: column; align-items: flex-start; }
/* the three columns, each scrolling by itself */
.cz-cols { display: grid; grid-template-columns: 136px 178px minmax(0, 1fr); grid-template-rows: minmax(0, 1fr); min-height: 0; }
.cz-sheet .cz-cols { flex: 1; }
.cz-col { position: relative; min-width: 0; padding-bottom: 14px; overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin; scrollbar-color: #dcc49b transparent; }
.cz-pop .cz-col, .cz-pop .cz-hits { max-height: clamp(170px, calc(100vh - 340px), 346px); min-height: 170px; }
.cz-col h4 { position: sticky; top: 0; z-index: 1; margin: 0; min-height: 38px; padding: 6px 16px 6px 18px; display: flex; align-items: center; gap: 4px 10px; background: inherit; color: #8f6d4a; font-size: 12.5px; font-weight: 600; letter-spacing: 1px; }
.cz-col h4 small { margin-inline-start: auto; font-size: 12px; font-weight: 400; letter-spacing: 0; text-align: end; line-height: 1.3; }
.k1 { background: #f1e2c8; } .k2 { background: #f7ecd9; } .k3 { background: var(--cream); }
.k3 h4 { padding: 6px 16px; }
.cz .cz-i { position: relative; width: 100%; min-height: 42px; padding-block: 6px; padding-inline: 18px 14px; display: flex; align-items: center; justify-content: space-between; gap: 8px; border: 0; background: none; color: #5b4232; font-size: 14.5px; line-height: 1.3; text-align: start; }
.cz-i span { min-width: 0; overflow-wrap: break-word; }
.cz-i small { flex: none; color: #8a6c50; font-size: 12.5px; }
.cz .cz-i:hover { color: var(--red); }
.cz .cz-i.on { color: var(--red); font-weight: 700; }
.k1 .cz-i.on { background: #f7ecd9; } .k2 .cz-i.on { background: var(--cream); }
.cz-i.on::before { content: ""; position: absolute; inset-inline-start: 0; top: 10px; bottom: 10px; width: 4px; border-start-end-radius: 3px; border-end-end-radius: 3px; background: var(--red); }
.cz-i.on small { color: var(--red); font-weight: 400; }
.cz-g { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; padding: 1px 16px 0; align-content: start; }
/* a city */
.cz .cz-c { display: flex; align-items: center; gap: 8px; min-width: 0; min-height: 58px; padding: 9px 12px; border: 0; border-radius: 12px; background: #fffdf8; box-shadow: inset 0 0 0 1px #eddcbd, 0 2px 6px rgba(120, 70, 20, .06); text-align: start; }
.cz-c > span { flex: 1; display: grid; gap: 1px; min-width: 0; }
.cz-c span > b { font-size: 15.5px; font-weight: 700; line-height: 1.3; overflow-wrap: anywhere; }
.cz-c small { color: var(--muted); font-size: 12.5px; overflow-wrap: anywhere; }
.cz-c small.me { color: #95540f; font-weight: 600; }
.cz-c em { flex: none; color: #7f5f41; font-style: normal; font-size: 12.5px; }
.cz-c em b { color: var(--red); font-size: 15px; font-weight: 700; }
.cz-c .ok { flex: none; width: 24px; height: 24px; display: grid; place-items: center; border-radius: 50%; background: var(--red); color: #ffe9b0; }
.cz button.cz-c:hover:not(:disabled) { box-shadow: inset 0 0 0 1.5px #dba94a, 0 6px 14px rgba(120, 70, 20, .14); }
.cz .cz-c.on { background: linear-gradient(135deg, #fdeec6, #f8d98c); box-shadow: inset 0 0 0 1.5px #dba94a; }
.cz-c.on span > b { color: var(--red-deep); } .cz-c.on small { color: #7b4a2a; }
.cz .cz-c:disabled { background: #f6ecdb; box-shadow: inset 0 0 0 1px #eadbc2; color: var(--muted); cursor: default; opacity: 1; }
.cz .cz-c.more { border: 1px dashed #dfc28c; background: rgba(251, 231, 179, .2); box-shadow: none; }
.cz-c.more span > b { color: #80602f; font-size: 13.5px; font-weight: 600; }
.cz-c mark { border-radius: 3px; background: #fbe2a0; color: #7c2016; padding: 0; box-shadow: 0 0 0 1px #fbe2a0; }
/* what the search found */
.cz-hits { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; align-content: start; padding: 14px 18px 18px; overflow-y: auto; overscroll-behavior: contain; }
.cz-sheet .cz-hits { flex: 1; min-height: 0; grid-template-columns: minmax(0, 1fr); padding: 12px 16px calc(24px + env(safe-area-inset-bottom)); }
.cz-none { grid-column: 1 / -1; margin: 0; padding: 30px 12px; text-align: center; color: var(--muted); overflow-wrap: anywhere; }
.cz-empty { flex: 1; }
.cz-foot { flex: none; display: flex; align-items: flex-start; gap: 6px; padding: 10px 18px 11px; background: #f4e8d3; color: #72594a; font-size: 12.5px; line-height: 1.5; }
.cz-foot svg { margin-top: 2px; color: #b98a3c; }
.cz-sheet .cz-foot { padding: 12px 16px calc(14px + env(safe-area-inset-bottom)); }
@media (min-width: 600px) { .cz-sheet .cz { height: min(85vh, 620px); height: min(85dvh, 620px); } }
@media (max-width: 599px) {
  .cz-cols { grid-template-columns: minmax(88px, min-content) clamp(108px, 31.8vw, 124px) minmax(0, 1fr); }
  .k1 { max-width: 112px; }
  .cz-col h4, .k3 h4 { padding: 6px 12px; }
  .cz .cz-i { min-height: 46px; padding-block: 7px; padding-inline: 12px 10px; }
  .k1 .cz-i small { display: none; }
  .cz-g { grid-template-columns: minmax(0, 1fr); gap: 9px; padding: 1px 12px 0; }
  .cz .cz-c { min-height: 56px; }
  .cz-c span > b { font-size: 15px; }
  .cz-hits .cz-c { min-height: 60px; }
}
@media (max-width: 379px) { .cz-c .ok { width: 20px; height: 20px; } .cz .cz-c { gap: 5px; padding: 9px 10px; } }
</style>
