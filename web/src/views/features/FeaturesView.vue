<script setup lang="ts">
// 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §5–§7, 图 02–04、09): every
// feature of the store by its group, a switch each. Only the owner switches
// (GJ3): turning one on shows what appears and the first steps (§6), turning
// one off lists what is still in use, each with where to finish it (§7, GJ6).
// Above them the system's suggestion and the common sets (§8, GJ9, GJ10).
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { isOwner, reloadUser, session } from '../../session'
import { FEATURE_GROUPS, featureUnseen } from '../../features'
import '../../officeStrings'
import './featureStrings'
import { BLOCK_GO, FEATURE_GO, FEATURE_STEPS, STAFF_LINE, blockText, featureName, type Block } from './featureStrings'
import { COMBO_ICON, tipWhy } from './tipStrings'
import type { FeatureTip } from '../../types'
import { catalog, titleOf, type Catalog, type Entry } from '../../help/catalog'
import { takeMe } from '../../help/walk'

interface FState { key: string; no: number; group: string; money?: boolean; requires?: string[]; on: boolean; locked?: boolean
  closed?: boolean; source?: string; changed_at?: string; changed_by?: string }
interface FLog { feature: string; on: boolean; source: string; by: string; at: string }
interface FCombo { key: string; features: string[]; on: boolean }
interface Features { groups: string[]; features: FState[]; on: number; total: number; log: FLog[]; combos?: FCombo[] }
interface FCheck { needed_by: string[]; blocks: Block[] }
interface FSkip { key: string; code: string }

const route = useRoute(), router = useRouter()
const bid = session.branchId
const data = ref<Features | null>(null), error = ref('')
const owner = computed(() => isOwner())
async function load() {
  try { data.value = await get<Features>(`/merchant/branches/${bid}/features`) } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
// the helper's how-tos are the first steps (§6); without the helper, none
const cat = ref<Catalog | null>(null)
onMounted(async () => { cat.value = await catalog('merchant').catch(() => null) })

const groups = computed(() => {
  const all = data.value?.features ?? []
  return FEATURE_GROUPS.filter(g => all.some(f => f.group === g))
    .map(g => ({ key: g, list: all.filter(f => f.group === g), on: all.filter(f => f.group === g && f.on).length }))
})
const byKey = (k: string) => data.value?.features.find(f => f.key === k)
const names = (keys: string[]) => keys.map(featureName).join('、')

// ?f=stock: the line of that feature, lit up (the helper's 去打开, a page's link);
// its switch is the helper's feat-lit (internal/help/catalog/merchant.json m.h.stock_on).
// &open=1 (看看 on a page's suggestion): its card opens too
const lit = ref('')
let opened = ''
watch(() => [route.query.f, data.value] as const, async ([f]) => {
  if (typeof f !== 'string' || !data.value) return
  lit.value = f
  const x = byKey(f)
  if (route.query.open === '1' && opened !== f && x && !x.on) { opened = f; void flip(x) }
  await nextTick()
  document.querySelector(`[data-feature="${f}"]`)?.scrollIntoView({ behavior: 'smooth', block: 'center' })
}, { immediate: true })

// 建议打开 (§8.1, GJ9): today's one, worked out if it was not; 看看 is its
// card, 不用了 is 30 days without it
const tip = ref<FeatureTip | null>(null), tipGone = ref(false)
const tipUrl = `/merchant/branches/${bid}/features/tip`
onMounted(async () => {
  if (owner.value) tip.value = (await post<{ tip: FeatureTip | null }>(tipUrl).catch(() => null))?.tip ?? null
})
const tipFeature = computed(() => {
  const f = tip.value && byKey(tip.value.feature)
  return f && !f.on && !f.locked && !f.closed ? f : null
})
function tipLook() {
  const f = tipFeature.value
  if (!f) return
  void post(`${tipUrl}/look`).catch(() => {})
  void flip(f)
}
async function tipNo() {
  tip.value = null; tipGone.value = true
  await post(`${tipUrl}/no`).catch(() => {})
}

// 常用组合 (§8.2, GJ10): the set's features that are off turn on at once,
// the card lists each with what appears; each still turns off on its own
const switchable = (k: string) => { const f = byKey(k); return !!f && !f.on && !f.locked && !f.closed }
const combo = ref<FCombo | null>(null), skipped = ref<FSkip[]>([])
const comboList = computed(() => (combo.value?.features ?? []).filter(switchable).map(k => byKey(k) as FState))
const comboAlso = computed(() => [...new Set(comboList.value.flatMap(f => f.requires ?? []))]
  .filter(k => !byKey(k)?.on && !combo.value?.features.includes(k)))
const comboSteps = computed<Entry[]>(() => (comboList.value.length ? FEATURE_STEPS[comboList.value[0].key] ?? [] : [])
  .map(id => cat.value?.entries.find(e => e.id === id)).filter((e): e is Entry => !!e))
function openCombo(c: FCombo) { cardErr.value = ''; skipped.value = []; combo.value = c }
async function sendCombo(then?: Entry) {
  const c = combo.value
  if (!c || busy.value) return
  busy.value = true; cardErr.value = ''
  const turning = [...comboList.value.map(f => f.key), ...comboAlso.value]
  try {
    const r = await post<Features & { skipped: FSkip[] }>(`/merchant/branches/${bid}/features/combos/${c.key}`)
    data.value = r
    skipped.value = r.skipped ?? []
    for (const k of turning) if (byKey(k)?.on) featureUnseen(k)
    combo.value = null
    await reloadUser()
    if (then && !skipped.value.length) await takeMe(then, router)
  } catch (e) { cardErr.value = (e as Error).message }
  busy.value = false
}
const errText = (code: string) => code === 'FEATURE_LOCKED' ? t('gj.err.locked') : code === 'FEATURE_CLOSED' ? t('gj.err.closed')
  : code === 'MEET_SPOT_NO_PLACE' ? t('gj.err.meet_place') : code

// the cards: turning on (what appears, first steps), turning off (what stops it)
const card = ref<{ f: FState; on: boolean; check: FCheck | null } | null>(null)
const busy = ref(false), cardErr = ref('')
async function flip(f: FState) {
  if (!owner.value || f.locked) return
  cardErr.value = ''
  if (f.on) {
    card.value = { f, on: false, check: null }
    try { card.value.check = await get<FCheck>(`/merchant/branches/${bid}/features/${f.key}/off-check`) } catch (e) { cardErr.value = (e as Error).message }
  } else card.value = { f, on: true, check: null }
}
// the features that need it and are on, or what in use keeps it (not the notices)
const stops = computed(() => {
  const c = card.value?.check
  return !!c && (c.needed_by.length > 0 || c.blocks.some(b => !b.notice && b.count > 0))
})
const shownBlocks = computed(() => (card.value?.check?.blocks ?? []).filter(b => b.count > 0))
// what turning it on turns on too (GJ23)
const alsoOn = computed(() => (card.value?.f.requires ?? []).filter(k => !byKey(k)?.on))
const steps = computed<Entry[]>(() => (card.value ? FEATURE_STEPS[card.value.f.key] ?? [] : [])
  .map(id => cat.value?.entries.find(e => e.id === id)).filter((e): e is Entry => !!e))

async function send(then?: Entry) {
  const c = card.value
  if (!c || busy.value) return
  busy.value = true; cardErr.value = ''
  try {
    data.value = await post<Features>(`/merchant/branches/${bid}/features/${c.f.key}`, { on: c.on })
    if (c.on) for (const k of [c.f.key, ...alsoOn.value]) featureUnseen(k)
    card.value = null
    await reloadUser()
    if (then) await takeMe(then, router)
  } catch (e) {
    const err = e as ApiError
    // what stopped it, said again by the server (someone started a count meanwhile)
    if (err.code === 'FEATURE_IN_USE' || err.code === 'FEATURE_NEEDED') c.check = err.details as FCheck
    else cardErr.value = ['FEATURE_LOCKED', 'FEATURE_CLOSED', 'MEET_SPOT_NO_PLACE'].includes(err.code) ? errText(err.code) : err.message
  }
  busy.value = false
}

const when = (at?: string) => at ? new Date(at).toLocaleString(undefined, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
const lockText = (f: FState) => t(f.on ? 'gj.locked_on' : 'gj.locked_off')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page gjpage" data-testid="features-page">
    <div class="ox-head">
      <div><h1>{{ t('gj.title') }}</h1><p class="ox-sub">{{ t('gj.sub') }}</p></div>
      <div v-if="data" class="ox-acts"><span class="gj-count" data-testid="features-count">{{ data.on }}/{{ data.total }}</span></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="data && !owner" class="ox-tip" data-testid="features-read-only">{{ t('gj.read_only') }}</div>

    <template v-if="data">
      <div v-if="tipFeature && tip" class="gj-tip" data-testid="features-tip" :data-feature="tip.feature">
        <span class="gj-tip-ico" aria-hidden="true">💡</span>
        <div class="grow"><b>{{ t('gjt.title', { name: featureName(tip.feature) }) }}</b>
          <p>{{ t('gjt.body', { why: tipWhy(tip), does: t('gj.d.' + tip.feature) }) }}</p></div>
        <button type="button" class="btn primary small" data-testid="features-tip-look" @click="tipLook">{{ t('gjt.look') }}</button>
        <button type="button" class="btn small" data-testid="features-tip-no" @click="tipNo">{{ t('gjt.no') }}</button>
      </div>
      <p v-else-if="tipGone" class="ox-tip" data-testid="features-tip-gone">{{ t('gjt.gone') }}</p>

      <section v-if="data.combos?.length" class="gj-combos" data-testid="feature-combos">
        <p class="muted small" style="margin:0">{{ t('gjc.head') }}</p>
        <div class="gj-combo-list">
          <div v-for="c in data.combos" :key="c.key" class="ox-panel gj-combo" :data-combo="c.key" :data-on="c.on" data-testid="feature-combo">
            <span class="gj-combo-ico" aria-hidden="true">{{ COMBO_ICON[c.key] }}</span>
            <b>{{ t('gjc.' + c.key) }}</b>
            <p class="muted small">{{ c.features.map(featureName).join(' · ') }}</p>
            <span v-if="c.on" class="tag ok" data-testid="combo-on">{{ t('gjc.on') }}</span>
            <button v-else-if="owner && c.features.some(switchable)" type="button" class="btn small" data-testid="combo-go"
              @click="openCombo(c)">{{ t('gjc.go') }}</button>
          </div>
        </div>
        <div v-for="s in skipped" :key="s.key" class="banner warn" style="margin:0" data-testid="combo-skipped" :data-feature="s.key">
          {{ t('gjc.skip', { name: featureName(s.key), why: errText(s.code) }) }}</div>
      </section>

      <section v-for="g in groups" :key="g.key" class="ox-panel gj-group" :data-group="g.key">
        <div class="ox-panel-h"><h2>{{ t('gj.g.' + g.key) }}</h2><span class="muted small">{{ t('gj.g_on', { n: g.on, m: g.list.length }) }}</span></div>
        <div v-for="f in g.list" :key="f.key" class="gj-row" :class="{ lit: lit === f.key, on: f.on }" :data-feature="f.key" :data-on="f.on" data-testid="feature-row">
          <div class="gj-text">
            <b>{{ featureName(f.key) }}</b>
            <p>{{ t('gj.d.' + f.key) }}</p>
            <p class="muted small">{{ t('gj.fit', { who: t('gj.u.' + f.key) }) }}</p>
            <p v-if="f.locked" class="gj-lock small" data-testid="feature-locked">{{ lockText(f) }}</p>
            <p v-if="f.closed" class="gj-lock small" data-testid="feature-closed">{{ t('gj.closed') }}</p>
            <p v-else-if="!owner && !f.on" class="muted small">{{ t('gj.ask_owner') }}</p>
            <router-link v-if="f.on && FEATURE_GO[f.key]" :to="FEATURE_GO[f.key]" class="small gj-go" data-testid="feature-go">{{ t('gj.go') }} ›</router-link>
          </div>
          <button type="button" role="switch" class="gj-sw" :class="{ on: f.on }" :aria-checked="f.on" :aria-label="featureName(f.key)"
            :disabled="!owner || f.locked" :data-help="lit === f.key ? 'feat-lit' : undefined" data-testid="feature-switch" @click="flip(f)"></button>
        </div>
      </section>

      <section class="ox-panel" data-testid="features-log">
        <div class="ox-panel-h"><h2>{{ t('gj.log') }}</h2></div>
        <p v-if="!data.log.length" class="muted small" style="margin:0">{{ t('gj.log_none') }}</p>
        <ul v-else class="gj-log">
          <li v-for="(l, i) in data.log" :key="i"><span class="muted">{{ when(l.at) }}</span>
            <span>{{ l.by || t('gj.src.' + l.source) }} · {{ t(l.on ? 'gj.log_on' : 'gj.log_off', { name: featureName(l.feature) }) }}</span>
            <span v-if="l.source !== 'owner'" class="tag">{{ t('gj.src.' + l.source) }}</span></li>
        </ul>
      </section>
    </template>
    <p v-else-if="!error" class="muted">{{ t('loading') }}</p>
  </div>

  <div v-if="card" class="sheet-mask" @click.self="card = null">
    <div class="sheet" :data-testid="card.on ? 'feature-on-card' : 'feature-off-card'" :data-feature="card.f.key">
      <div class="sheet-head"><h2>{{ t(card.on ? 'gj.on.title' : 'gj.off.title', { name: featureName(card.f.key) }) }}</h2></div>
      <div class="sheet-body stack">
        <template v-if="card.on">
          <div><b class="small">{{ t('gj.on.adds') }}</b><p style="margin:2px 0 0">{{ t('gj.a.' + card.f.key) }}</p></div>
          <div v-if="STAFF_LINE[card.f.key]"><b class="small">{{ t('gj.on.staff') }}</b><p style="margin:2px 0 0">{{ t('gj.w.' + card.f.key) }}</p>
            <p v-if="byKey('roles')?.on" class="muted small" style="margin:2px 0 0">{{ t('gj.on.roles') }}</p></div>
          <p v-if="alsoOn.length" class="ox-tip" data-testid="feature-also-on">{{ t('gj.on.needs', { names: names(alsoOn) }) }}</p>
          <div v-if="steps.length"><b class="small">{{ t('gj.on.first') }}</b>
            <ol class="gj-steps"><li v-for="s in steps" :key="s.id">{{ titleOf(cat, s) }}</li></ol></div>
        </template>
        <template v-else>
          <p v-if="!card.check && !cardErr" class="muted">{{ t('loading') }}</p>
          <template v-else-if="card.check">
            <p v-if="stops" class="banner warn" style="margin:0" data-testid="feature-stops">{{ t('gj.off.stop') }}</p>
            <p v-if="card.check.needed_by.length" data-testid="feature-needed">{{ t('gj.off.needed', { names: names(card.check.needed_by) }) }}
              <router-link :to="{ query: { f: card.check.needed_by[0] } }" class="small" @click="card = null">{{ t('gj.off.fix') }} ›</router-link></p>
            <div v-for="b in shownBlocks" :key="b.kind" class="gj-block" :class="{ notice: b.notice }" :data-kind="b.kind" data-testid="feature-block">
              <span class="grow">{{ blockText(b) }}</span>
              <router-link v-if="!b.notice && BLOCK_GO[b.kind]" :to="BLOCK_GO[b.kind]" class="small" data-testid="feature-block-go">{{ t('gj.off.fix') }} ›</router-link>
            </div>
            <template v-if="!stops">
              <p class="muted small" style="margin:0">{{ t('gj.off.hides') }}</p>
              <p class="small" style="margin:0">{{ t('gj.off.again') }}</p>
            </template>
          </template>
        </template>
        <div v-if="cardErr" class="banner bad" data-testid="feature-error">{{ cardErr }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="card = null">{{ t('cancel') }}</button>
        <template v-if="card.on">
          <button v-if="steps.length" type="button" class="btn grow" :disabled="busy" data-testid="feature-on-only" @click="send()">{{ t('gj.on.only') }}</button>
          <button type="button" class="btn primary grow" :disabled="busy" data-testid="feature-on-go"
            @click="send(steps[0])">{{ t(steps.length ? 'gj.on.go' : 'gj.on.just') }}</button>
        </template>
        <button v-else-if="card.check && !stops" type="button" class="btn primary grow" :disabled="busy" data-testid="feature-off-go" @click="send()">{{ t('gj.off.go') }}</button>
      </div>
    </div>
  </div>

  <div v-if="combo" class="sheet-mask" @click.self="combo = null">
    <div class="sheet" data-testid="combo-card" :data-combo="combo.key">
      <div class="sheet-head"><h2>{{ t('gjc.card', { name: t('gjc.' + combo.key) }) }}</h2></div>
      <div class="sheet-body stack">
        <p class="muted small" style="margin:0">{{ t('gjc.card_sub', { n: comboList.length + comboAlso.length }) }}</p>
        <div v-for="f in comboList" :key="f.key" class="gj-combo-item" :data-feature="f.key" data-testid="combo-item">
          <b>{{ featureName(f.key) }}</b><p>{{ t('gj.a.' + f.key) }}</p></div>
        <p v-if="comboAlso.length" class="ox-tip" data-testid="combo-also-on">{{ t('gj.on.needs', { names: names(comboAlso) }) }}</p>
        <div v-if="comboSteps.length"><b class="small">{{ t('gjc.first', { name: featureName(comboList[0].key) }) }}</b>
          <ol class="gj-steps"><li v-for="s in comboSteps" :key="s.id">{{ titleOf(cat, s) }}</li></ol></div>
        <div v-if="cardErr" class="banner bad" data-testid="feature-error">{{ cardErr }}</div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="combo = null">{{ t('cancel') }}</button>
        <button v-if="comboSteps.length" type="button" class="btn grow" :disabled="busy" data-testid="combo-only" @click="sendCombo()">{{ t('gj.on.only') }}</button>
        <button type="button" class="btn primary grow" :disabled="busy" data-testid="combo-send"
          @click="sendCombo(comboSteps[0])">{{ t(comboSteps.length ? 'gj.on.go' : 'gj.on.just') }}</button>
      </div>
    </div>
  </div>
  </div>
</template>

<style scoped>
.gjpage { display: grid; gap: 14px; }
.gj-count { font-size: 20px; font-weight: 700; color: var(--brand); font-variant-numeric: tabular-nums; }
.gj-group { display: grid; gap: 0; }
.gj-group .ox-panel-h { display: flex; align-items: baseline; gap: 10px; margin-bottom: 4px; }
.gj-group h2 { font-size: 17px; color: #2f1810; margin: 0; }
.gj-row { display: flex; gap: 14px; align-items: flex-start; padding: 12px 0; border-top: 1px solid var(--line); }
.gj-row:first-of-type { border-top: 0; }
.gj-row.lit { background: #fdf3df; margin: 0 -14px; padding: 12px 14px; border-radius: 10px; }
.gj-text { flex: 1; min-width: 0; }
.gj-text b { font-size: 15px; color: #2f1810; }
.gj-text p { margin: 2px 0 0; font-size: 13.5px; line-height: 1.55; }
.gj-go { display: inline-block; margin-top: 4px; font-weight: 600; }
.gj-lock { color: #8a5a12; }
.gj-sw { flex: none; position: relative; width: 44px; height: 26px; border-radius: 13px; border: 0; background: #d8cfc4; cursor: pointer; margin-top: 2px; }
.gj-sw::after { content: ""; position: absolute; width: 22px; height: 22px; border-radius: 50%; background: #fff; top: 2px; inset-inline-start: 2px; transition: inset-inline-start .12s; box-shadow: 0 1px 2px rgba(0,0,0,.2); }
.gj-sw.on { background: var(--ok, #2e7d32); }
.gj-sw.on::after { inset-inline-start: 20px; }
.gj-sw:disabled { opacity: .55; cursor: not-allowed; }
.gj-log { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; font-size: 13.5px; }
.gj-log li { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: center; }
.gj-steps { margin: 4px 0 0; padding-inline-start: 20px; display: grid; gap: 2px; }
.gj-block { display: flex; gap: 10px; align-items: baseline; padding: 8px 10px; border-radius: 8px; background: #fbeee9; font-size: 13.5px; }
.gj-block.notice { background: #fdf3df; }
.gj-tip { display: flex; gap: 12px; align-items: center; padding: 14px 16px; border-radius: 12px; background: #fff8ea; border: 1px solid #f0d9a8; }
.gj-tip b { color: #2f1810; font-size: 15px; }
.gj-tip p { margin: 2px 0 0; font-size: 13.5px; color: #6b5a4e; line-height: 1.5; }
.gj-tip-ico { font-size: 24px; flex: none; }
.gj-combos { display: grid; gap: 8px; }
.gj-combo-list { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 10px; }
.gj-combo { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; margin: 0; }
.gj-combo b { font-size: 15px; color: #2f1810; }
.gj-combo p { margin: 0; flex: 1; line-height: 1.5; }
.gj-combo-ico { font-size: 22px; }
.gj-combo-item b { font-size: 14.5px; color: #2f1810; }
.gj-combo-item p { margin: 2px 0 0; font-size: 13.5px; line-height: 1.5; }
@media (max-width: 600px) { .gj-tip { flex-wrap: wrap; } .gj-tip .grow { flex-basis: calc(100% - 40px); } }
</style>
