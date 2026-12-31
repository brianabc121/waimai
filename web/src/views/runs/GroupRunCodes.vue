<script setup lang="ts">
// The store's 拼单码 and the saved places for its group orders
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31–SJ33, mockup 08). The code, one a
// brand: its poster "扫码一起点", a new code, under the receipts or not, and
// what it brought in 30 days. The places: each one's map point, name and shelf, who
// watches it, how many order there, its lasting code's poster for the
// lobby, and its weekly plan: the days, the times, the groups it is sent
// to, the rest of the run, the days skipped, paused. Nothing here works
// money out: the fee and the minimum are the store's own numbers.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { money, t, toMajor, toMinor } from '../../i18n'
import { session } from '../../session'
import { brandsHere, multiBrand } from '../../brands'
import { deskGroups, type GroupDeskItem } from '../../groups'
import { payCodes, type PayCode } from '../../groupRuns'
import { addDays, dayLabel, todayIn } from '../../service'
import type { DeliveryTerms } from '../../addresses'
import type { Picked } from '../../picked'
import type { Branch } from '../../types'
import { get } from '../../api'
import { latest } from '../../retry'
import { tick } from '../../tick'
import { addPlace, codeLink, daysText, listCodes, listPlaces, nextText, placeError, placeLink, planText, removePlace, resetCode, savePlace, savePlan,
  setCodeReceipt, type RunCode, type RunPlace, type RunPlan } from '../../runPlaces'
import { drawRunPoster } from './runPoster'
import '../../officeStrings'
import PlaceDesk from '../PlaceDesk.vue'

const bid = session.branchId!
const branch = ref<Branch | null>(null)
const places = ref<RunPlace[]>([])
const groups = ref<GroupDeskItem[]>([])
const codes = ref<PayCode[]>([])
const picked = ref(0)
const place = computed(() => places.value.find(p => p.id === picked.value) ?? null)
const error = ref(''), note = ref(''), busy = ref(false), loaded = ref(false)
const tz = computed(() => branch.value?.timezone ?? 'Asia/Manila')
const cur = computed(() => branch.value?.currency ?? '')
const brands = computed(() => brandsHere().filter(b => b.active && b.delivery))

async function load() {
  places.value = await listPlaces(bid)
  if (!place.value) picked.value = places.value[0]?.id ?? 0
  loaded.value = true
}
onMounted(async () => {
  try {
    const [m, d] = await Promise.all([get<{ branch: Branch }>(`/merchant/branches/${bid}/setup`), deskGroups(bid).catch(() => null)])
    branch.value = m.branch
    groups.value = (d?.groups ?? []).filter(g => g.status === 'active' && !g.meetup) // a plan goes to none of a meetup's
    void payCodes(bid).then(c => { codes.value = c.filter(x => x.file_id) }).catch(() => null)
    void listCodes(bid).then(c => { storeCodes.value = c; scBrand.value = c[0]?.brand_id ?? 0; codesLoaded.value = true })
      .catch(e => { error.value = placeError(e) })
    await load()
  } catch (e) { error.value = placeError(e) }
})

// the store's 拼单码 (SJ31), the brand's picked when there are several
const storeCodes = ref<RunCode[]>([])
const scBrand = ref(0), codesLoaded = ref(false)
const sc = computed(() => storeCodes.value.find(c => c.brand_id === scBrand.value) ?? null)
const scPoster = ref('')
// a poster drawn for one no longer looked at is thrown away: its logo may take seconds (review d70f746 F19-13)
const scDraw = latest(), placeDraw = latest()
watch(() => sc.value && sc.value.brand_id + ':' + sc.value.code, async () => {
  const c = sc.value, mine = scDraw.next()
  scPoster.value = ''
  if (!c) return
  try {
    const pic = await drawRunPoster({ brand: c.brand, logo: c.logo, title: t('gp.sc.ps_title'), line: t('gp.sc.ps_line'), note: t('gp.sc.ps_note'),
      link: codeLink(c), code: c.code, tag: t('gp.sc.ps_tag'), scan: t('gp.sc.ps_scan'), codeLine: t('gp.sc.ps_code', { code: c.code }) })
    if (mine()) scPoster.value = pic
  } catch (e) { if (mine()) error.value = (e as Error).message }
})
const putCode = (c: RunCode) => { storeCodes.value = storeCodes.value.map(x => x.brand_id === c.brand_id ? c : x) }
async function newCode() {
  const c = sc.value
  if (!c || !confirm(t('gp.sc.reset_ask'))) return
  busy.value = true; error.value = ''
  try { putCode(await resetCode(bid, c.brand_id)); note.value = t('gp.sc.reset_done') } catch (e) { error.value = placeError(e) } finally { busy.value = false }
}
async function codeReceipt(on: boolean) {
  const c = sc.value
  if (!c) return
  busy.value = true; error.value = ''
  try { putCode(await setCodeReceipt(bid, c.brand_id, on)) } catch (e) { error.value = placeError(e) } finally { busy.value = false }
}
function saveCodePoster() {
  const c = sc.value
  if (!scPoster.value || !c) return
  const a = document.createElement('a')
  a.href = scPoster.value; a.download = `group-order-${c.code}.png`; a.click()
}

// a place: new, or one to change
const pf = reactive({ on: false, id: 0, brand: 0, name: '', line: '', lat: null as number | null, lng: null as number | null, shelf: '' })
const picking = ref(false)
const terms = ref<DeliveryTerms | null>(null)
function openPlace(p?: RunPlace) {
  Object.assign(pf, p
    ? { on: true, id: p.id, brand: p.brand_id, name: p.name, line: p.line, lat: p.lat, lng: p.lng, shelf: p.shelf }
    : { on: true, id: 0, brand: brands.value[0]?.id ?? 0, name: '', line: '', lat: null, lng: null, shelf: '' })
  terms.value = null; error.value = ''
}
// what the window said goes with it (review bea0966 F18+F19-9)
function shutPlace() { pf.on = false; error.value = '' }
function placed(p: Picked, tm: DeliveryTerms | null) {
  pf.lat = p.lat; pf.lng = p.lng; pf.line = p.address || p.name
  if (!pf.name.trim()) pf.name = (p.name || p.address).slice(0, 30)
  terms.value = tm; picking.value = false
}
async function submitPlace() {
  if (pf.lat == null || !pf.name.trim()) { error.value = t('gr.f.place_need'); return }
  busy.value = true; error.value = ''
  try {
    const x = { brand_id: pf.brand || undefined, name: pf.name.trim(), line: pf.line, lat: pf.lat, lng: pf.lng, shelf: pf.shelf.trim() }
    const p = pf.id ? await savePlace(bid, pf.id, x) : await addPlace(bid, x)
    pf.on = false
    await load()
    picked.value = p.id
  } catch (e) { error.value = placeError(e) } finally { busy.value = false }
}
async function drop(p: RunPlace) {
  if (!confirm(t('gp.remove_ask', { name: p.name }))) return
  busy.value = true
  try { await removePlace(bid, p.id); picked.value = 0; await load() } catch (e) { error.value = placeError(e) } finally { busy.value = false }
}

// the plan of the place picked
const pl = reactive({
  days: [] as number[], serve: '12:00', before: 60, post: '09:00', groups: [] as number[], tell: true,
  fee: 0, min: 0, need: '' as number | '', max: '' as number | '', note: '', first: false, onPage: false, wait: 15,
  items: [] as { item_id: number; cap: number | null }[], skips: [] as string[], paused: false,
})
const skipDay = ref('')
function fillPlan(p: RunPlace) {
  const x = p.plan, r = x.run
  Object.assign(pl, {
    days: [...x.days], serve: x.serve, before: x.close_before, post: x.post, groups: [...x.groups], tell: x.tell,
    fee: toMajor(r.fee), min: toMajor(r.min_order), need: r.need_orders ?? '', max: r.max_orders ?? '', note: r.note, first: r.pay === 'first',
    onPage: r.on_page, wait: r.wait_minutes || 15, items: r.items ?? [], skips: [...x.skips], paused: x.paused,
  })
}
// filled for another place (or the same at another brand), not each time
// the list is read again: what is typed and not saved stays (review d70f746 F19-19)
watch(() => place.value && place.value.id + ':' + place.value.brand_id, () => { if (place.value) fillPlan(place.value) }, { immediate: true })
const myGroups = computed(() => groups.value.filter(g => g.brand_id === place.value?.brand_id))
const WD = computed(() => t('rn.pl.wd').split(','))
function toggleDay(d: number) { pl.days = pl.days.includes(d) ? pl.days.filter(x => x !== d) : [...pl.days, d].sort() }
function toggleGroup(id: number) { pl.groups = pl.groups.includes(id) ? pl.groups.filter(x => x !== id) : [...pl.groups, id] }
const skipChoices = computed(() => Array.from({ length: 60 }, (_, i) => addDays(todayIn(tz.value), i + 1)).filter(d => !pl.skips.includes(d)))
function addSkip() { if (skipDay.value && !pl.skips.includes(skipDay.value)) pl.skips = [...pl.skips, skipDay.value].sort(); skipDay.value = '' }
const planIn = computed<RunPlan>(() => ({
  days: pl.days, serve: pl.serve, close_before: Number(pl.before), post: pl.post, groups: pl.groups, tell: pl.tell, skips: pl.skips, paused: pl.paused,
  run: { fee: toMinor(pl.fee), min_order: toMinor(pl.min), need_orders: pl.need === '' ? null : Number(pl.need), need_amount: null,
    max_orders: pl.max === '' ? null : Number(pl.max), items: pl.items, note: pl.note.trim(), on_page: pl.onPage, wait_minutes: pl.wait,
    pay: pl.first ? 'first' : 'any' },
}))
// want: what a button changes (paused, no days). The form shows it once it
// is saved: a pause that failed read "恢复" while the plan went on (review
// d70f746 F19-14).
async function submitPlan(want: Partial<RunPlan> = {}) {
  const p = place.value
  if (!p) return
  busy.value = true; error.value = ''
  try {
    const x = await savePlan(bid, p.id, { ...planIn.value, ...want })
    places.value = places.value.map(y => y.id === x.id ? x : y)
    if (picked.value === x.id) fillPlan(x)
    note.value = t('gp.plan.saved')
  } catch (e) { error.value = placeError(e) } finally { busy.value = false }
}
function planOff() { void submitPlan({ days: [], paused: false }) }

// what the list says of a plan
function planCell(p: RunPlace): { tag: string; tone: string; line: string } {
  if (!p.plan.days.length) return { tag: t('gp.no_plan'), tone: '', line: '' }
  if (p.plan.paused) return { tag: t('gp.paused'), tone: 'warn', line: daysText(p.plan.days) }
  return { tag: daysText(p.plan.days), tone: 'ok', line: planText(p.plan) }
}
const lastLine = (p: RunPlace) => p.last_why && p.last_on ? t('gp.last.' + p.last_why, { d: p.last_on.slice(5) }) : ''

// the place's poster: its lasting code for the lobby
const poster = ref(''), drawing = ref(false)
async function draw(p: RunPlace) {
  const mine = placeDraw.next()
  drawing.value = true; poster.value = ''
  try {
    const title = p.plan.days.length && !p.plan.paused
      ? t('gp.ps.title', { days: daysText(p.plan.days), serve: p.plan.serve }) : t('rn.pl.title', { place: p.name })
    const pic = await drawRunPoster({ brand: p.brand_name, logo: p.logo, title, line: p.name, note: t('gp.ps.note'), link: placeLink(p),
      code: p.code, scan: t('gp.ps.scan'), codeLine: t('gp.ps.code', { code: p.code }) })
    if (mine()) poster.value = pic
  } catch (e) { if (mine()) error.value = (e as Error).message } finally { if (mine()) drawing.value = false }
}
// drawn again when the place or what its plan says changes
watch(() => place.value && [place.value.id, place.value.name, place.value.plan.days.join(), place.value.plan.serve, place.value.plan.paused].join('|'),
  () => { if (place.value) void draw(place.value) })
function savePoster() {
  const p = place.value
  if (!poster.value || !p) return
  const a = document.createElement('a')
  a.href = poster.value; a.download = `place-${p.code}.png`; a.click()
}
async function copyLink() {
  const p = place.value
  if (!p) return
  try { await navigator.clipboard.writeText(placeLink(p)); note.value = t('gr.sh.copied') } catch { note.value = placeLink(p) }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page gpc" data-testid="run-places">
    <div class="ox-head">
      <div><h1>{{ t('gp.title') }}</h1><p class="ox-sub"><router-link to="/merchant/group-runs">{{ t('gr.nav') }}</router-link> / {{ t('gp.title_sub') }}</p></div>
    </div>
    <div v-if="error && !pf.on" class="banner bad" data-testid="gp-error" @click="error = ''">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="gp-note" @click="note = ''">{{ note }}</div>

    <!-- the store's 拼单码: scanned, a customer starts a group order here -->
    <section class="ox-panel gpc-store" data-testid="sc-card">
      <div class="ox-panel-h"><h2>{{ t('gp.sc.title') }} <small class="muted">{{ t('gp.sc.sub') }}</small></h2>
        <select v-if="storeCodes.length > 1" v-model.number="scBrand" class="gpc-brand" data-testid="sc-brand">
          <option v-for="c in storeCodes" :key="c.brand_id" :value="c.brand_id">{{ c.brand }}</option></select></div>
      <p v-if="codesLoaded && !sc" class="small muted" data-testid="sc-none">{{ t('gp.sc.none') }}</p>
      <div v-else-if="sc" class="gpc-store-b">
        <div class="gpc-pic sm">
          <img v-if="scPoster" :src="scPoster" :alt="t('gp.sc.ps_title')" data-testid="sc-poster" :data-link="codeLink(sc)" />
          <span v-else class="small muted">{{ t('gr.sh.drawing') }}</span>
        </div>
        <div class="gpc-store-i">
          <div class="gpc-link small muted" dir="ltr" data-testid="sc-link" :data-code="sc.code">{{ codeLink(sc) }}</div>
          <div class="gpc-go start">
            <button type="button" class="btn primary" :disabled="!scPoster" data-testid="sc-save" @click="saveCodePoster">⤓ {{ t('gr.sh.save') }}</button>
            <button type="button" class="btn" :disabled="busy" data-testid="sc-reset" @click="newCode">{{ t('gp.sc.reset') }}</button>
          </div>
          <label class="check"><input type="checkbox" :checked="sc.receipt" :disabled="busy" data-testid="sc-receipt" @change="tick($event, codeReceipt, () => !!sc?.receipt)" />
            {{ t('gp.sc.receipt') }}</label>
          <p class="small muted" data-testid="sc-stats">{{ t('gp.sc.stats', { scans: sc.scans, starts: sc.starts, orders: sc.orders }) }}</p>
          <p class="small muted">{{ t('gp.sc.hint') }}</p>
        </div>
      </div>
    </section>

    <section class="ox-panel flush gpc-places">
      <div class="ox-panel-h"><h2>{{ t('gp.nav') }} <small class="muted">{{ t('gp.sub') }}</small></h2>
        <button type="button" class="btn primary small" data-testid="gp-add" :disabled="!brands.length" @click="openPlace()">+ {{ t('gp.add') }}</button></div>
      <div v-if="loaded && !places.length" class="ox-empty" data-testid="gp-none">{{ t('gp.none') }}</div>
      <div v-else class="ox-scroll">
        <table class="data gpc-table">
          <thead><tr><th>{{ t('gp.col.place') }}</th><th>{{ t('gp.col.shelf') }}</th><th>{{ t('gp.col.plan') }}</th>
            <th class="r">{{ t('gp.col.watchers') }}</th><th class="r">{{ t('gp.col.avg') }}</th><th>{{ t('gp.col.code') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="p in places" :key="p.id" :class="{ on: p.id === picked }" data-testid="gp-row" :data-id="p.id" :data-code="p.code" @click="picked = p.id">
              <td><b>{{ p.name }}</b><span v-if="multiBrand()" class="ox-tag">{{ p.brand_name }}</span><div class="small muted">{{ p.line }}</div></td>
              <td class="small">{{ p.shelf || '—' }}</td>
              <td><span class="ox-pill" :class="planCell(p).tone" data-testid="gp-plan-tag">{{ planCell(p).tag }}</span>
                <div class="small muted">{{ planCell(p).line }}</div>
                <div v-if="p.next && !p.plan.paused" class="small muted" data-testid="gp-next">{{ t('gp.next', { t: nextText(p.next, tz) }) }}</div>
                <div v-if="lastLine(p)" class="small warn" data-testid="gp-last">{{ lastLine(p) }}</div></td>
              <td class="r" data-testid="gp-watchers">{{ p.watchers }}</td>
              <td class="r">{{ p.avg != null ? t('gp.avg', { n: Math.round(p.avg) }) : '—' }}</td>
              <td><button type="button" class="btn small" data-testid="gp-poster" @click.stop="picked = p.id">⤓ {{ t('gp.poster') }}</button></td>
              <td class="gpc-acts"><router-link class="btn link small" :to="{ path: '/merchant/group-runs/new', query: { place: String(p.id) } }" data-testid="gp-start" @click.stop>{{ t('gp.start') }}</router-link>
                <button type="button" class="btn link small" data-testid="gp-edit" @click.stop="openPlace(p)">{{ t('gp.edit') }}</button>
                <button type="button" class="btn link small" data-testid="gp-remove" :disabled="busy" @click.stop="drop(p)">{{ t('gp.remove') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="place" class="gpc-cols">
      <!-- the weekly plan -->
      <section class="ox-panel gpc-plan" data-testid="gp-plan" :data-id="place.id">
        <div class="ox-panel-h"><h2>{{ t('gp.plan.title', { name: place.name }) }}</h2></div>
        <div class="gpc-row"><span class="l">{{ t('gp.plan.days') }}</span>
          <div class="gpc-days"><button v-for="d in 7" :key="d" type="button" :class="{ on: pl.days.includes(d) }" :data-testid="'gp-wd-' + d" @click="toggleDay(d)">{{ WD[d - 1] }}</button></div></div>
        <template v-if="pl.days.length">
          <div class="gpc-row"><span class="l">{{ t('gp.plan.time') }}</span>
            <div class="gpc-times">
              <input v-model="pl.serve" type="time" required data-testid="gp-serve" /><span>{{ t('gp.plan.serve') }}</span>
              <input v-model.number="pl.before" type="number" min="20" max="720" class="gpc-num" data-testid="gp-before" /><span>{{ t('gp.plan.before') }}</span>
              <input v-model="pl.post" type="time" required data-testid="gp-post" /><span>{{ t('gp.plan.post') }}</span>
            </div></div>
          <div class="gpc-row"><span class="l">{{ t('gp.plan.to') }}</span>
            <div class="gpc-checks">
              <label v-for="g in myGroups" :key="g.id" class="check"><input type="checkbox" :checked="pl.groups.includes(g.id)" :data-testid="'gp-group-' + g.id" @change="toggleGroup(g.id)" /> {{ g.name }}</label>
              <small v-if="!myGroups.length" class="muted">{{ t('gp.plan.no_groups') }}</small>
              <label class="check"><input v-model="pl.tell" type="checkbox" data-testid="gp-tell" /> {{ t('gp.plan.tell', { n: place.watchers }) }}</label>
            </div></div>
          <div class="gpc-row"><span class="l">{{ t('gp.plan.rest') }}</span>
            <div class="gpc-rest">
              <label>{{ t('gp.plan.fee') }} <input v-model.number="pl.fee" type="number" min="0" step="0.01" class="gpc-num" data-testid="gp-fee" /></label>
              <label>{{ t('gp.plan.min') }} <input v-model.number="pl.min" type="number" min="0" step="0.01" class="gpc-num" data-testid="gp-min" /></label>
              <label>{{ t('gp.plan.need') }} <input v-model="pl.need" type="number" min="2" max="200" class="gpc-num" :placeholder="t('gp.plan.need_none')" data-testid="gp-need" /></label>
              <label>{{ t('gp.plan.max') }} <input v-model="pl.max" type="number" min="1" max="999" class="gpc-num" :placeholder="t('gp.plan.max_none')" data-testid="gp-max" /></label>
              <label class="gpc-wide">{{ t('gp.plan.note') }} <input v-model="pl.note" maxlength="100" :placeholder="t('gr.f.note_ph')" data-testid="gp-note" /></label>
              <label class="check"><input v-model="pl.first" type="checkbox" :disabled="!codes.length && !pl.first" data-testid="gp-first" /> {{ t('gp.plan.pay_first') }}</label>
              <label class="check"><input v-model="pl.onPage" type="checkbox" data-testid="gp-on-page" /> {{ t('gp.plan.on_page') }}</label>
              <small class="muted gpc-wide">{{ t('gp.plan.rest_v', { fee: money(toMinor(pl.fee), cur), min: money(toMinor(pl.min), cur),
                need: pl.need === '' ? t('gp.plan.need_none') : t('gp.plan.need_n', { n: pl.need }), max: pl.max === '' ? t('gp.plan.max_none') : t('gp.plan.max_n', { n: pl.max }),
                items: pl.items.length ? t('gp.plan.items_n', { n: pl.items.length }) : t('gp.plan.items_all') }) }}</small>
            </div></div>
          <div class="gpc-row"><span class="l">{{ t('gp.plan.skips') }}</span>
            <div class="gpc-skips">
              <span v-for="d in pl.skips" :key="d" class="ox-tag" data-testid="gp-skip">{{ dayLabel(d) }} <button type="button" class="btn link small" @click="pl.skips = pl.skips.filter(x => x !== d)">✕</button></span>
              <select v-model="skipDay" data-testid="gp-skip-day" @change="addSkip"><option value="">{{ t('gp.plan.skip_add') }}</option>
                <option v-for="d in skipChoices" :key="d" :value="d">{{ dayLabel(d) }}</option></select>
            </div></div>
          <div class="ox-tip small">ⓘ {{ t('gp.plan.tip', { post: pl.post }) }}</div>
        </template>
        <p v-else class="small muted">{{ t('gp.plan.none_tip') }}</p>
        <div class="gpc-go">
          <button v-if="place.plan.days.length" type="button" class="btn" :disabled="busy" data-testid="gp-off" @click="planOff">{{ t('gp.plan.off') }}</button>
          <button v-if="place.plan.days.length" type="button" class="btn" :disabled="busy" data-testid="gp-pause" @click="submitPlan({ paused: !pl.paused })">{{ pl.paused ? t('gp.plan.resume') : t('gp.plan.pause') }}</button>
          <button type="button" class="btn primary" :disabled="busy || (!pl.days.length && !place.plan.days.length)" data-testid="gp-save-plan" @click="submitPlan()">{{ t('gp.plan.save') }}</button>
        </div>
      </section>

      <!-- the place's lasting code -->
      <section class="ox-panel gpc-code" data-testid="gp-code">
        <div class="ox-panel-h"><h2>{{ t('gp.col.code') }}</h2></div>
        <div class="gpc-pic">
          <img v-if="poster" :src="poster" :alt="place.name" data-testid="gp-poster-img" :data-link="placeLink(place)" />
          <span v-else class="small muted">{{ drawing ? t('gr.sh.drawing') : '' }}</span>
        </div>
        <div class="gpc-go">
          <button type="button" class="btn primary" :disabled="!poster" data-testid="gp-poster-save" @click="savePoster">⤓ {{ t('gr.sh.save') }}</button>
          <button type="button" class="btn" data-testid="gp-copy" @click="copyLink">{{ t('gr.sh.copy') }}</button>
        </div>
        <div class="gpc-link small muted" dir="ltr" data-testid="gp-link">{{ placeLink(place) }}</div>
      </section>
    </div>

    <!-- a place: new or changed -->
    <div v-if="pf.on" class="sheet-mask" @click.self="shutPlace">
      <form class="sheet gpc-form" data-testid="gp-form" @submit.prevent="submitPlace">
        <div class="sheet-head row between"><b>{{ pf.id ? t('gp.f.edit') : t('gp.f.new') }}</b>
          <button type="button" class="btn link" @click="shutPlace">{{ t('close') }}</button></div>
        <div class="gpc-form-b">
          <label v-if="multiBrand() && !pf.id">{{ t('gp.f.brand') }}
            <select v-model.number="pf.brand" data-testid="gp-brand"><option v-for="b in brands" :key="b.id" :value="b.id">{{ b.name }}</option></select></label>
          <button type="button" class="btn small" data-testid="gp-pick" @click="picking = true">📍 {{ pf.lat == null ? t('gr.f.pick') : t('gr.f.repick') }}</button>
          <span v-if="pf.line" class="small muted" data-testid="gp-line">{{ pf.line }}</span>
          <input v-model="pf.name" maxlength="30" :placeholder="t('gr.f.place_name_ph')" data-testid="gp-name" />
          <small class="muted">{{ t('gr.f.place_name') }}</small>
          <input v-model="pf.shelf" maxlength="50" :placeholder="t('gr.f.shelf_ph')" data-testid="gp-shelf" />
          <small class="muted">{{ t('gr.f.shelf') }}</small>
          <small v-if="terms" :class="terms.deliverable ? 'ok' : 'warn'">{{ terms.deliverable
            ? t('gr.f.terms_in', { fee: money(terms.fee, cur), min: money(terms.min_order, cur) }) : t('gr.f.terms_out') }}</small>
          <div v-if="error" class="banner bad small" data-testid="gp-dlg-error">{{ error }}</div>
          <button class="btn primary" :disabled="busy" data-testid="gp-save">{{ t('gp.f.save') }}</button>
        </div>
      </form>
    </div>
    <div v-if="picking && branch" class="sheet-mask" @click.self="picking = false">
      <div class="sheet tall gpc-map">
        <PlaceDesk :slug="branch.slug" :currency="branch.currency" :start="pf.lat != null && pf.lng != null ? { lat: pf.lat, lng: pf.lng } : null" :name="pf.line" keepable
          :shop="branch.lat != null && branch.lng != null ? { lat: branch.lat, lng: branch.lng, name: branch.name } : null"
          @done="placed" @close="picking = false" />
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.gpc-table tbody tr { cursor: pointer; }
.gpc-table tbody tr.on td { background: #fdf0ea; }
.gpc-table tbody tr.on td:first-child { box-shadow: inset 3px 0 0 var(--brand); }
.gpc-table .ox-tag { margin-inline-start: 6px; }
.gpc-table .warn { color: #a15c07; }
.gpc-acts { white-space: nowrap; }
.gpc-cols { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 14px; align-items: start; margin-top: 14px; }
.gpc-plan { display: grid; gap: 12px; }
.gpc-row { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 10px; align-items: start; }
.gpc-row > .l { color: #6f5a4b; padding-top: 7px; }
.gpc-days { display: flex; flex-wrap: wrap; gap: 6px; }
.gpc-days button { width: 40px; height: 40px; border-radius: 10px; border: 1px solid var(--line); background: #fff; font: inherit; cursor: pointer; color: #4a382c; }
.gpc-days button.on { background: var(--brand); border-color: var(--brand); color: #fff; font-weight: 700; }
.gpc-times { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; }
.gpc-times span { color: #6f5a4b; font-size: 13px; }
.gpc-times input[type=time] { width: 130px; }
.gpc-skips select { width: auto; }
.gpc-num { width: 90px; }
.gpc-checks { display: flex; flex-wrap: wrap; gap: 6px 14px; padding-top: 6px; }
.gpc-rest { display: flex; flex-wrap: wrap; gap: 8px 14px; align-items: center; }
.gpc-rest > label { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #6f5a4b; }
.gpc-wide { flex-basis: 100%; }
.gpc-wide input { flex: 1; }
.gpc-skips { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.gpc-go { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; }
.gpc-code { display: grid; gap: 10px; }
.gpc-pic { display: grid; place-items: center; min-height: 220px; background: #f6efe4; border-radius: 14px; padding: 10px; }
.gpc-pic img { display: block; max-width: 100%; max-height: 420px; border-radius: 10px; box-shadow: 0 4px 16px rgba(90, 40, 15, .14); }
.gpc-link { word-break: break-all; text-align: center; user-select: all; }
.gpc-store { margin-bottom: 14px; }
.gpc-store .ox-panel-h, .gpc-places .ox-panel-h { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.gpc-places .ox-panel-h { padding: 12px 16px; }
.ox-panel-h h2 small { font-weight: 400; font-size: 13px; margin-inline-start: 6px; }
.gpc-brand { width: auto; }
.gpc-store-b { display: grid; grid-template-columns: 240px minmax(0, 1fr); gap: 16px; align-items: start; }
.gpc-pic.sm { min-height: 160px; }
.gpc-pic.sm img { max-height: 340px; }
.gpc-store-i { display: grid; gap: 10px; align-content: start; }
.gpc-store-i .gpc-link { text-align: start; }
.gpc-store-i p { margin: 0; }
.gpc-go.start { justify-content: flex-start; }
.gpc-form { max-width: 460px; }
.gpc-form-b { padding: 12px 16px 16px; display: grid; gap: 8px; }
.gpc-form-b label { display: grid; gap: 4px; }
.gpc-form-b .btn.small { justify-self: start; }
.gpc-form-b small { margin-top: -4px; }
.gpc-form-b small.ok { color: #2f7a2a; } .gpc-form-b small.warn { color: #a15c07; }
.gpc-map { max-width: 720px; height: min(86vh, 760px); }
@media (max-width: 980px) {
  .gpc-cols, .gpc-store-b { grid-template-columns: 1fr; }
  .gpc-row { grid-template-columns: 1fr; gap: 4px; }
  .gpc-row > .l { padding: 0; }
}
</style>
