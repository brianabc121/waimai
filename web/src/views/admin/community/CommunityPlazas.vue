<script setup lang="ts">
// "广场城市" (docs/FEED_PLAZA_DESIGN.md §10.2, §12.4, §12.5, §13.3, 效果图
// 11、12): the emergency switch; each country's rules; the cities made from
// the stores' addresses, to merge, split, name in every language, open or
// close, and put in a state (slow, strict, read-only) for some hours; the
// stores kept out of the plaza for now.
import { computed, onMounted, reactive, ref } from 'vue'
import { LANGS } from '../../../langs'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { fmtDateTime } from '../util'
import { monitor } from '../monitor'
import { adminPlazas, communityPause, liftPlazaPause, mergePlazas, PLAZA_STATES, savePlaza, savePlazaCountry, setPlazaState, splitPlaza, translatePlazaName,
  type AdminPlaza, type AdminPlazaCountry, type AdminPlazaList } from './community'

const data = ref<AdminPlazaList | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
async function load() {
  try {
    data.value = await adminPlazas()
    monitor.communityPaused = data.value.paused
  } catch (e) { error.value = communityError(e) }
}
onMounted(load)
// the city's address taken, or written wrong
function plazaError(e: unknown): string {
  if (e instanceof ApiError && e.code === 'PLAZA_SLUG_TAKEN') return t('cy.pz.slug_taken')
  if (e instanceof ApiError && e.code === 'VALIDATION' && /address/.test(e.message)) return t('cy.pz.slug_bad')
  return communityError(e)
}
async function run(fn: () => Promise<unknown>, done = t('cy.pz.saved')) {
  busy.value = true; error.value = ''; note.value = ''
  try { await fn(); note.value = done; await load() } catch (e) { error.value = plazaError(e) } finally { busy.value = false }
}

// ---- the switch ----
function pause(on: boolean) {
  if (on && !confirm(t('cy.pz.pause_confirm'))) return
  void run(() => communityPause(on))
}

// ---- countries ----
const saveCountry = (c: AdminPlazaCountry) => run(() => savePlazaCountry(c.code, { mode: c.mode, age_min: c.age_min, phone_prefix: c.phone_prefix.trim() }))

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
const saveState = (p: AdminPlaza) => run(() => setPlazaState(p.id, stateOf(p).state, stateOf(p).hours))
const setOpen = (p: AdminPlaza, open: string) => run(() => savePlaza(p.id, { name: p.name, names: p.names, open }))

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
const countryName = (cc: string) => { try { return new Intl.DisplayNames(['zh'], { type: 'region' }).of(cc) ?? cc } catch { return cc } }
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
          <thead><tr><th>{{ t('cy.pz.c_code') }}</th><th>{{ t('cy.pz.c_mode') }}</th><th>{{ t('cy.pz.c_age') }}</th><th>{{ t('cy.pz.c_prefix') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="c in data.countries" :key="c.code" data-testid="cyp-country" :data-cc="c.code">
              <td>{{ countryName(c.code) }} <small class="muted">{{ c.code }}</small></td>
              <td><select v-model="c.mode"><option v-for="m in ['open', 'stores', 'closed']" :key="m" :value="m">{{ t('cy.pz.mode.' + m) }}</option></select></td>
              <td><input v-model.number="c.age_min" type="number" min="0" max="21" class="num" /></td>
              <td><input v-model="c.phone_prefix" maxlength="6" placeholder="+84" class="num" /></td>
              <td><button type="button" class="btn small" :disabled="busy" data-testid="cyp-country-save" @click="saveCountry(c)">{{ t('cy.s.save') }}</button></td>
            </tr>
          </tbody>
        </table>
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
                <small class="muted">{{ t('cy.pz.stores') }} {{ p.stores }}</small></div>
              <div class="places small">
                <span v-for="pl in p.places" :key="pl.province + pl.city" class="pl">{{ pl.city }}<small class="muted">{{ pl.province ? ' · ' + pl.province : '' }} ({{ pl.stores }})</small>
                  <button v-if="p.places.length > 1" type="button" class="btn link small" @click="split(p, pl.province, pl.city)">{{ t('cy.pz.split') }}</button></span>
              </div>
              <div class="small muted">{{ t('cy.pz.day', { c: p.posts_24h, s: p.store_posts_24h, o: p.open_cases }) }}</div>
              <div class="ctl">
                <button type="button" class="btn small" data-testid="cyp-names" @click="openNames(p)">{{ t('cy.pz.rename') }}</button>
                <select :value="p.open" data-testid="cyp-open" @change="setOpen(p, ($event.target as HTMLSelectElement).value)">
                  <option v-for="o in ['auto', 'on', 'off']" :key="o" :value="o">{{ t('cy.pz.open.' + o, { n: data.open_stores }) }}</option></select>
                <select v-model="stateOf(p).state" data-testid="cyp-state"><option v-for="s in PLAZA_STATES" :key="s" :value="s">{{ t('cy.pz.st.' + s) }}</option></select>
                <label v-if="stateOf(p).state !== 'normal'" class="hours">{{ t('cy.pz.hours') }} <input v-model.number="stateOf(p).hours" type="number" min="0" max="720" class="num" /></label>
                <button type="button" class="btn small" :disabled="busy" data-testid="cyp-state-save" @click="saveState(p)">{{ t('cy.s.save') }}</button>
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
