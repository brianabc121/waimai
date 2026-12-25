<script setup lang="ts">
// "广场城市" (docs/FEED_PLAZA_DESIGN.md §10.2, §12.4, §12.5, §13.3, 效果图
// 11、12): the emergency switch; each country's rules; the cities made from
// the stores' addresses, to merge, split, name in every language, open or
// close, and put in a state (slow, strict, read-only) for some hours; the
// stores kept out of the plaza for now. Each city reads what is within its
// reach of its middle (docs/PLAZA_RADIUS_DESIGN.md §11): the platform sets
// the middle and reach, a country's reach and how close two cities are to
// merge by themselves, and merges the cities it is told are close.
import { computed, defineAsyncComponent, onMounted, reactive, ref } from 'vue'
import { LANGS } from '../../../langs'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDateTime } from '../util'
import { monitor } from '../monitor'
import { parseLatLng } from '../../../maps'
import type { Picked } from '../../../picked'
import { countryName } from '../../../coupons'
import { adminPlazas, communityPause, liftPlazaPause, mergePlazas, PLAZA_STATES, savePlaza, savePlazaCircle, savePlazaCountry, setPlazaState, splitPlaza, translatePlazaName,
  type AdminPlaza, type AdminPlazaCountry, type AdminPlazaList, type PlazaMergeHint } from './community'

const PlaceDesk = defineAsyncComponent(() => import('../../PlaceDesk.vue'))

const data = ref<AdminPlazaList | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
// a country's row changed and not saved stays when the page is read again
// after another save; saved is the row just saved (review 5b80f72 F07b-7)
let given: Record<string, string> = {}
const rowKey = (c: AdminPlazaCountry) => JSON.stringify([c.mode, c.age_min, c.phone_prefix, c.radius_km, c.merge_km, c.customer_video, c.store_video])
async function load(saved: string | number = '') {
  try {
    const x = await adminPlazas()
    const edited = new Map((data.value?.countries ?? []).filter(c => c.code !== saved && given[c.code] !== undefined && rowKey(c) !== given[c.code]).map(c => [c.code, c]))
    given = Object.fromEntries(x.countries.map(c => [c.code, rowKey(c)]))
    x.countries = x.countries.map(c => edited.get(c.code) ?? c)
    const before = new Map((data.value?.plazas ?? []).map(p => [p.id, p.state]))
    data.value = x
    // each city's state as the server has it now, unless changed here and
    // not saved; cities merged away leave the ticked ones (review 5b80f72 F07b-17)
    const now = new Map(x.plazas.map(p => [p.id, p]))
    for (const id of Object.keys(states).map(Number)) {
      const p = now.get(id), st = states[id]
      if (!p) { delete states[id]; continue }
      if (id === saved || (st.state === before.get(id) && st.hours === 0)) states[id] = { state: p.state, hours: 0 }
    }
    for (const id of [...ticked]) if (!now.has(id)) ticked.delete(id)
    monitor.communityPaused = data.value.paused
  } catch (e) { error.value = communityError(e) }
}
onMounted(() => load())
// the city's address taken, or written wrong
function plazaError(e: unknown): string {
  if (e instanceof ApiError && e.code === 'PLAZA_SLUG_TAKEN') return t('cy.pz.slug_taken')
  if (e instanceof ApiError && e.code === 'PLAZA_MERGE_RESTRICTED') return t('cy.pz.merge_restricted')
  if (e instanceof ApiError && e.code === 'VALIDATION' && /address/.test(e.message)) return t('cy.pz.slug_bad')
  return communityError(e)
}
async function run(fn: () => Promise<unknown>, done = t('cy.pz.saved'), saved: string | number = '') {
  busy.value = true; error.value = ''; note.value = ''
  try { await fn(); note.value = done; await load(saved) } catch (e) { error.value = plazaError(e) } finally { busy.value = false }
}

// ---- the switch ----
function pause(on: boolean) {
  if (on && !confirm(t('cy.pz.pause_confirm'))) return
  void run(() => communityPause(on))
}

// ---- countries ----
const saveCountry = (c: AdminPlazaCountry) => run(() => savePlazaCountry(c.code, { mode: c.mode, age_min: c.age_min, phone_prefix: c.phone_prefix.trim(),
  radius_km: c.radius_km, merge_km: c.merge_km, customer_video: c.customer_video, store_video: c.store_video }), undefined, c.code)
const countryOf = (cc: string) => data.value?.countries.find(c => c.code === cc)

// ---- the circle: middle and reach (docs/PLAZA_RADIUS_DESIGN.md §11) ----
const circling = ref<{ p: AdminPlaza; at: string; radius: number | '' } | null>(null), picking = ref(false), circleBad = ref('')
const fmtAt = (c: [number, number] | null) => c ? `${c[0].toFixed(5)}, ${c[1].toFixed(5)}` : ''
const openCircle = (p: AdminPlaza) => {
  circleBad.value = ''
  circling.value = { p, at: p.center_set ? fmtAt(p.center) : '', radius: p.own_radius_km ?? '' }
}
// the map opens on the middle written, else the city's
const pickFrom = computed(() => {
  const c = circling.value && (parseLatLng(circling.value.at) ?? circling.value.p.center)
  return c ? { lat: c[0], lng: c[1] } : null
})
function picked(x: Picked) {
  if (circling.value) circling.value.at = fmtAt([x.lat, x.lng])
  picking.value = false
}
function saveCircle() {
  const c = circling.value
  if (!c) return
  const at = c.at.trim() ? parseLatLng(c.at) : null
  if (c.at.trim() && !at) { circleBad.value = t('cy.pz.center_bad'); return }
  void run(async () => { await savePlazaCircle(c.p.id, { center: at, radius_km: c.radius === '' ? 0 : Number(c.radius) }); circling.value = null })
}

// ---- merge hints ----
function mergeHint(h: PlazaMergeHint) {
  if (!confirm(t('cy.pz.merge_confirm', { n: 1, name: h.into_name }))) return
  void run(() => mergePlazas(h.into, [h.from]))
}

// ---- cities ----
const byCountry = computed(() => {
  const out: { code: string; plazas: AdminPlaza[] }[] = []
  for (const p of data.value?.plazas ?? []) {
    let g = out.find(x => x.code === p.country)
    if (!g) out.push(g = { code: p.country, plazas: [] })
    g.plazas.push(p)
  }
  return out
})
const ticked = reactive(new Set<number>())
const tick = (p: AdminPlaza) => { if (ticked.has(p.id)) ticked.delete(p.id); else ticked.add(p.id) }
function mergeHere(p: AdminPlaza) {
  const from = [...ticked].filter(id => id !== p.id)
  if (!from.length || !confirm(t('cy.pz.merge_confirm', { n: from.length, name: p.name }))) return
  void run(async () => { await mergePlazas(p.id, from); ticked.clear() })
}
function split(p: AdminPlaza, province: string, city: string) {
  if (!confirm(t('cy.pz.split_confirm', { city }))) return
  void run(() => splitPlaza(p.id, { country: p.country, province, city }))
}
const states = reactive<Record<number, { state: string; hours: number }>>({})
const stateOf = (p: AdminPlaza) => (states[p.id] ??= { state: p.state, hours: 0 })
const saveState = (p: AdminPlaza) => run(() => setPlazaState(p.id, stateOf(p).state, stateOf(p).hours), undefined, p.id)
const setOpen = (p: AdminPlaza, open: string) => run(() => savePlaza(p.id, { name: p.name, names: p.names, open }))
// whether the city's plaza shows hot posts from past its circle (docs/PLAZA_HEAT_DESIGN.md §6.5)
// The box goes back to what is saved when it was not: the browser had ticked
// it already, and nothing of the page changed to draw it again (review
// d70f746 F06…F09b-10).
async function setHeatIn(p: AdminPlaza, box: HTMLInputElement) {
  await run(() => savePlaza(p.id, { name: p.name, names: p.names, open: p.open, heat_in: box.checked }))
  if (error.value) box.checked = p.heat_in
}

// ---- names ----
const others = LANGS.map(l => l.code).filter(c => c !== 'zh')
const naming = ref<{ p: AdminPlaza; name: string; names: Record<string, string>; slug: string } | null>(null)
const openNames = (p: AdminPlaza) => { naming.value = { p, name: p.name, names: { ...p.names }, slug: p.slug } }
async function autoTr() {
  const n = naming.value
  if (!n || !n.name.trim()) return
  busy.value = true; error.value = ''
  try { n.names = { ...n.names, ...(await translatePlazaName(n.name.trim())).names } } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}
function saveNames() {
  const n = naming.value
  if (!n) return
  void run(async () => { await savePlaza(n.p.id, { name: n.name.trim(), names: n.names, open: n.p.open, slug: n.slug.trim().toLowerCase() }); naming.value = null })
}

const lift = (id: number) => run(() => liftPlazaPause(id))
// in the language the page is in (review 5b80f72 F07b-22): countryName from coupons
</script>

<template>
  <div class="page cyp" data-testid="community-plazas">
    <div v-if="error" class="banner bad" data-testid="cyp-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cyp-note">{{ note }}</div>
    <p class="muted small">{{ t('cy.pz.intro') }}</p>
    <template v-if="data">
      <div class="card switch" :class="{ on: data.paused }" data-testid="cyp-switch">
        <div class="grow"><h3>{{ t('cy.pz.pause') }}</h3><p class="small muted">{{ t('cy.pz.pause_hint') }}</p>
          <p v-if="data.paused && data.paused_at" class="small bad-text">{{ t('cy.pz.paused_bar', { at: fmtDateTime(data.paused_at) }) }}</p></div>
        <button v-if="!data.paused" type="button" class="btn danger" :disabled="busy" data-testid="cyp-pause-on" @click="pause(true)">{{ t('cy.pz.pause_on') }}</button>
        <button v-else type="button" class="btn primary" :disabled="busy" data-testid="cyp-pause-off" @click="pause(false)">{{ t('cy.pz.pause_off') }}</button>
      </div>

      <div class="card">
        <h3>{{ t('cy.pz.countries') }}</h3>
        <table class="tbl">
          <thead><tr><th>{{ t('cy.pz.c_code') }}</th><th>{{ t('cy.pz.c_mode') }}</th><th>{{ t('cy.pz.c_age') }}</th><th>{{ t('cy.pz.c_prefix') }}</th>
            <th>{{ t('cy.pz.c_radius') }}</th><th>{{ t('cy.pz.c_merge') }}</th><th>{{ t('cy.pz.c_video') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="c in data.countries" :key="c.code" data-testid="cyp-country" :data-cc="c.code">
              <td>{{ countryName(c.code) }} <small class="muted">{{ c.code }}</small></td>
              <td><select v-model="c.mode"><option v-for="m in ['open', 'stores', 'closed']" :key="m" :value="m">{{ t('cy.pz.mode.' + m) }}</option></select></td>
              <td><input v-model.number="c.age_min" type="number" min="0" max="21" class="num" /></td>
              <td><input v-model="c.phone_prefix" maxlength="6" placeholder="+84" class="num" /></td>
              <td><input v-model.number="c.radius_km" type="number" min="5" max="500" class="num" data-testid="cyp-country-radius" /></td>
              <td><input v-model.number="c.merge_km" type="number" min="0" max="100" class="num" data-testid="cyp-country-merge" /></td>
              <td class="vids"><label><input v-model="c.customer_video" type="checkbox" data-testid="cyp-video-customer" /> {{ t('cy.pz.c_video_c') }}</label>
                <label><input v-model="c.store_video" type="checkbox" data-testid="cyp-video-store" /> {{ t('cy.pz.c_video_s') }}</label></td>
              <td><button type="button" class="btn small" :disabled="busy" data-testid="cyp-country-save" @click="saveCountry(c)">{{ t('cy.s.save') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="data.hints.length" class="card" data-testid="cyp-hints">
        <h3>{{ t('cy.pz.hints') }}</h3>
        <p class="small muted">{{ t('cy.pz.hints_hint') }}</p>
        <div v-for="h in data.hints" :key="h.into + '-' + h.from" class="hint" data-testid="cyp-hint" :data-into="h.into" :data-from="h.from">
          <span>{{ t('cy.pz.hint_line', { from: h.from_name, into: h.into_name, km: h.km }) }}
            <span v-if="h.restricted" class="tag" :title="t('cy.pz.hint_restricted_hint')" data-testid="cyp-hint-restricted">{{ t('cy.pz.hint_restricted') }}</span></span>
          <button type="button" class="btn small" :disabled="busy" data-testid="cyp-hint-go" @click="mergeHint(h)">{{ t('cy.pz.hint_go', { into: h.into_name }) }}</button>
        </div>
      </div>

      <div class="card">
        <h3>{{ t('cy.pz.cities') }}</h3>
        <p class="small muted">{{ t('cy.pz.merge_hint') }}</p>
        <p v-if="!data.plazas.length" class="muted">{{ t('cy.pz.none') }}</p>
        <section v-for="g in byCountry" :key="g.code">
          <h4>{{ countryName(g.code) }}</h4>
          <div v-for="p in g.plazas" :key="p.id" class="city" :class="{ off: !p.shown }" data-testid="cyp-city" :data-id="p.id">
            <label class="tk"><input type="checkbox" :checked="ticked.has(p.id)" @change="tick(p)" /></label>
            <div class="info">
              <div class="row1"><b>{{ p.name }}</b><small class="muted mono" data-testid="cyp-slug-text">/{{ p.slug }}</small>
                <span class="tag" :class="p.shown ? 'ok' : ''">{{ p.shown ? t('cy.pz.shown') : t('cy.pz.hidden') }}</span>
                <span v-if="p.state !== 'normal'" class="tag warn">{{ t('cy.pz.st.' + p.state) }}<template v-if="p.state_until"> · {{ t('cy.pz.until', { at: fmtDateTime(p.state_until) }) }}</template></span>
                <small class="muted">{{ t('cy.pz.stores') }} {{ p.stores }}</small>
                <span v-if="p.no_auto" class="tag" :title="t('cy.pz.no_auto_hint')">{{ t('cy.pz.no_auto') }}</span></div>
              <div class="small reach" data-testid="cyp-reach">
                <template v-if="p.center">{{ t('cy.pz.reach', { km: p.radius_km, s: p.circle_stores, p: p.posts_30d }) }}<template v-if="p.own_radius_km === null"> （{{ t('cy.pz.radius_country') }}）</template>
                  · <span class="muted">{{ p.center_set ? t('cy.pz.center_by_platform') : t('cy.pz.center_by_stores') }} {{ fmtAt(p.center) }}</span></template>
                <span v-else class="muted">{{ t('cy.pz.no_center') }}</span>
              </div>
              <div class="places small">
                <span v-for="pl in p.places" :key="pl.province + pl.city" class="pl" data-testid="cyp-place" :data-auto="pl.auto ? 1 : undefined">{{ pl.city }}<small class="muted">{{ pl.province ? ' · ' + pl.province : '' }} ({{ pl.stores }})</small>
                  <span v-if="pl.auto" class="tag auto">{{ t('cy.pz.auto') }}</span>
                  <button v-if="p.places.length > 1" type="button" class="btn link small" @click="split(p, pl.province, pl.city)">{{ t('cy.pz.split') }}</button></span>
              </div>
              <div class="small muted">{{ t('cy.pz.day', { c: p.posts_24h, s: p.store_posts_24h, o: p.open_cases }) }}</div>
              <div class="ctl">
                <button type="button" class="btn small" data-testid="cyp-names" @click="openNames(p)">{{ t('cy.pz.rename') }}</button>
                <button type="button" class="btn small" data-testid="cyp-circle" @click="openCircle(p)">{{ t('cy.pz.circle') }}</button>
                <select :value="p.open" data-testid="cyp-open" @change="setOpen(p, ($event.target as HTMLSelectElement).value)">
                  <option v-for="o in ['auto', 'on', 'off']" :key="o" :value="o">{{ t('cy.pz.open.' + o, { n: data.open_stores }) }}</option></select>
                <select v-model="stateOf(p).state" data-testid="cyp-state"><option v-for="s in PLAZA_STATES" :key="s" :value="s">{{ t('cy.pz.st.' + s) }}</option></select>
                <label v-if="stateOf(p).state !== 'normal'" class="hours">{{ t('cy.pz.hours') }} <input v-model.number="stateOf(p).hours" type="number" min="0" max="720" class="num" /></label>
                <button type="button" class="btn small" :disabled="busy" data-testid="cyp-state-save" @click="saveState(p)">{{ t('cy.s.save') }}</button>
                <label class="heatin small" :title="t('cy.pz.heat_in_hint')"><input type="checkbox" :checked="p.heat_in" :disabled="busy" data-testid="cyp-heat-in" @change="setHeatIn(p, $event.target as HTMLInputElement)" /> {{ t('cy.pz.heat_in') }}</label>
                <button v-if="ticked.size && (ticked.size > 1 || !ticked.has(p.id))" type="button" class="btn small primary" :disabled="busy" data-testid="cyp-merge" @click="mergeHere(p)">{{ t('cy.pz.merge_here') }}</button>
              </div>
            </div>
          </div>
        </section>
      </div>

      <div class="card">
        <h3>{{ t('cy.pz.pauses') }}</h3>
        <p v-if="!data.pauses.length" class="small muted">{{ t('cy.pz.no_pauses') }}</p>
        <div v-for="x in data.pauses" :key="x.id" class="pause" data-testid="cyp-pause">
          <b>{{ x.store }}</b><span class="small muted">{{ t('cy.ai_rule', { rule: x.rule }) }} · {{ t('cy.pz.until', { at: fmtDateTime(x.until) }) }}<template v-if="x.note"> · {{ x.note }}</template></span>
          <button type="button" class="btn small" :disabled="busy" @click="lift(x.id)">{{ t('cy.pz.lift') }}</button>
        </div>
      </div>
    </template>

    <div v-if="circling" class="sheet-mask" @click.self="circling = null">
      <form class="sheet" data-testid="cyp-circle-sheet" @submit.prevent="saveCircle">
        <div class="sheet-head"><b>{{ circling.p.name }} · {{ t('cy.pz.circle') }}</b></div>
        <div class="sheet-body circle">
          <p class="small muted">{{ t('cy.pz.circle_hint') }}</p>
          <label><span>{{ t('cy.pz.center') }}</span>
            <input v-model="circling.at" :placeholder="circling.p.center ? fmtAt(circling.p.center) : t('cy.pz.center_ph')" data-testid="cyp-center" /></label>
          <div class="row gap">
            <button type="button" class="btn small" data-testid="cyp-center-pick" @click="picking = true">{{ t('cy.pz.center_pick') }}</button>
            <button type="button" class="btn small" data-testid="cyp-center-stores" @click="circling.at = ''">{{ t('cy.pz.center_stores') }}</button>
          </div>
          <label><span>{{ t('cy.pz.radius_in', { km: countryOf(circling.p.country)?.radius_km ?? 100 }) }}</span>
            <input v-model="circling.radius" type="number" min="5" max="500" class="num" data-testid="cyp-radius" /></label>
          <p v-if="circleBad" class="bad-text small">{{ circleBad }}</p>
        </div>
        <div class="sheet-foot row between"><button type="button" class="btn" @click="circling = null">{{ t('cancel') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="cyp-circle-save">{{ t('cy.s.save') }}</button></div>
      </form>
    </div>
    <div v-if="picking && circling" class="sheet-mask" @click.self="picking = false">
      <div class="sheet tall"><PlaceDesk :start="pickFrom" keepable @done="picked" @close="picking = false" /></div>
    </div>

    <div v-if="naming" class="sheet-mask" @click.self="naming = null">
      <form class="sheet" data-testid="cyp-names-sheet" @submit.prevent="saveNames">
        <div class="sheet-head"><b>{{ t('cy.pz.rename') }}</b></div>
        <div class="sheet-body names">
          <label><span>{{ t('cy.pz.zh') }}</span><input v-model="naming.name" maxlength="60" required data-testid="cyp-name-zh" /></label>
          <button type="button" class="btn small" :disabled="busy || !naming.name.trim()" data-testid="cyp-auto-tr" @click="autoTr">{{ t('cy.pz.auto_tr') }}</button>
          <label v-for="l in others" :key="l"><span>{{ LANGS.find(x => x.code === l)?.name ?? l }}</span><input v-model="naming.names[l]" maxlength="60" :data-lang="l" /></label>
          <label class="slug"><span>{{ t('cy.pz.slug') }}</span><span class="pre mono">/mall/{{ naming.p.country.toLowerCase() }}/</span><input v-model="naming.slug" maxlength="50" pattern="[a-z0-9]+(-[a-z0-9]+)*" spellcheck="false" data-testid="cyp-slug" /></label>
          <small class="muted">{{ t('cy.pz.slug_hint') }}</small>
        </div>
        <div class="sheet-foot row between"><button type="button" class="btn" @click="naming = null">{{ t('cancel') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="cyp-names-save">{{ t('cy.s.save') }}</button></div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.cyp { display: grid; gap: 12px; max-width: 1100px; }
.heatin { display: inline-flex; gap: 6px; align-items: center; white-space: nowrap; }
.heatin input { width: auto; }
h3 { margin: 0 0 8px; font-size: 15px; }
h4 { margin: 14px 0 6px; font-size: 14px; color: var(--muted); font-weight: 500; }
.switch { display: flex; align-items: center; gap: 16px; }
.switch.on { border-color: var(--bad); background: #fdecea; }
.switch p { margin: 4px 0 0; }
.danger { background: var(--bad); border-color: var(--bad); color: #fff; }
.tbl { width: 100%; border-collapse: collapse; font-size: 14px; }
.tbl th, .tbl td { text-align: start; padding: 6px 8px; border-bottom: 1px solid var(--line); }
.tbl th { font-weight: 500; color: var(--muted); font-size: 12px; }
.num { width: 80px; font: inherit; padding: 4px 6px; border: 1px solid var(--line); border-radius: 6px; }
select { width: auto; font: inherit; padding: 4px 6px; }
.city { display: grid; grid-template-columns: 24px minmax(0, 1fr); gap: 8px; padding: 10px 0; border-top: 1px solid var(--line); }
.city.off .row1 b { color: var(--muted); }
.tk { padding-top: 2px; }
.info { display: grid; gap: 4px; min-width: 0; }
.row1 { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.places { display: flex; flex-wrap: wrap; gap: 4px 14px; }
.pl { display: inline-flex; align-items: center; gap: 4px; }
.ctl { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 4px; }
.reach { color: var(--text); }
.tag.auto { font-size: 11px; padding: 0 5px; }
.hint { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; padding: 8px 0; border-top: 1px solid var(--line); }
.circle { display: grid; gap: 10px; }
.circle label { display: grid; gap: 4px; }
.circle .num { width: 120px; }
.vids label { display: flex; gap: 6px; align-items: center; white-space: nowrap; font-size: 13px; }
.gap { gap: 8px; }
.hours { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; }
.pause { display: flex; align-items: center; gap: 12px; padding: 8px 0; border-top: 1px solid var(--line); }
.pause .small { flex: 1; }
.names { display: grid; gap: 8px; }
.names label { display: grid; grid-template-columns: 120px minmax(0, 1fr); gap: 8px; align-items: center; }
.names input { font: inherit; padding: 6px 8px; border: 1px solid var(--line); border-radius: 6px; }
.names label.slug { grid-template-columns: 120px auto minmax(0, 1fr); gap: 4px; }
.names .pre { color: var(--muted); font-size: 13px; }
.names > small { margin-inline-start: 128px; }
.mono { font-family: ui-monospace, Menlo, Consolas, monospace; }
.names > .btn { justify-self: start; }
</style>
