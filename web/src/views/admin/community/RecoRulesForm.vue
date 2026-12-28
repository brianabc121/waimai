<script setup lang="ts">
// "推荐规则" (docs/PLAZA_RECO_DESIGN.md §12.2, 效果图 08): the numbers "推荐"
// goes by, card by card as the design lists them (the four factors, the
// city's share, how many each source brings, the kept places and limits,
// what is not shown again, how interests are kept, what the same people
// liked), with what each may be and what it began as. No switch over any of
// it (RC76): saved, the next batch anyone is given goes by them. Every
// saving is listed with who, when, and what from what.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { ago, fmtDateTime } from '../util'
import {
  RULE_CARDS, badBox, flatOf, loadRecoRules, rangeOf, recoRulesPage, rr, rrBad, rrChanged, rrDirty, rrReset, rrSave, rrUndo, runRecoSimilar, whyBad,
  type RecoChange, type RecoDiff,
} from './recoRules'

const emit = defineEmits<{ try: [] }>()
const error = ref('')
onMounted(async () => { try { await loadRecoRules() } catch (e) { error.value = communityError(e) } })
const defaults = computed(() => rr.page ? flatOf(rr.page.defaults) : {})
const has = (k: string) => k in rr.flat
const shown = (v: number) => String(Math.round(v * 1000) / 1000)
async function save() {
  error.value = ''
  try { await rrSave() } catch (e) { error.value = communityError(e) }
}

// a change of the log in words
function diffText(d: RecoDiff): string {
  const k = t('cy.rr.f.' + d.k)
  if (!d.was) return t('cy.rr.d.added', { k, to: shown(d.to) })
  if (!d.is) return t('cy.rr.d.gone', { k, from: shown(d.from) })
  return t('cy.rr.d.fromto', { k, from: shown(d.from), to: shown(d.to) })
}
const logLine = (c: RecoChange) => c.changes.map(diffText).join('；')

// "喜欢这条的人还喜欢": counted every hour; "现在重算" counts now
const simBusy = ref(false), simRan = ref(-1)
async function runSim() {
  if (simBusy.value || !rr.page) return
  simBusy.value = true; error.value = ''
  try {
    const n = (await runRecoSimilar()).counted
    // only how things stand is read again: what is on the form stays
    const p = await recoRulesPage()
    rr.page.similar_at = p.similar_at; rr.page.similar = p.similar
    simRan.value = n
  } catch (e) { error.value = communityError(e) } finally { simBusy.value = false }
}
</script>

<template>
  <div class="rrf" data-testid="reco-rules">
    <div class="row wrap top">
      <span v-if="rrDirty" class="tag warn" data-testid="rr-dirty" :data-n="rrChanged.length">{{ t('cy.rr.dirty', { n: rrChanged.length }) }}</span>
      <span v-if="rr.done && !rrDirty" class="small ok" data-testid="rr-saved">✓ {{ t('cy.rr.saved') }}</span>
      <span class="grow"></span>
      <button v-if="rrDirty" type="button" class="btn" data-testid="rr-undo" @click="rrUndo">{{ t('cy.rr.undo') }}</button>
      <button type="button" class="btn" data-testid="rr-reset" @click="rrReset">{{ t('cy.rr.reset') }}</button>
      <button type="button" class="btn" :disabled="rrBad.length > 0" data-testid="rr-try" @click="emit('try')">{{ t('cy.rr.try') }}</button>
      <button type="button" class="btn primary" :disabled="rr.busy || !rrDirty || rrBad.length > 0" data-testid="rr-save" @click="save">{{ t('cy.rr.save') }}</button>
    </div>
    <div v-if="error" class="banner bad" data-testid="rr-error">{{ error }}</div>
    <div v-if="rr.stale && rrDirty" class="banner warn" data-testid="rr-stale">{{ t('cy.rr.stale', { n: rrChanged.length }) }}</div>
    <div v-if="rrBad.length" class="banner warn" data-testid="rr-bad" :data-n="rrBad.length">{{ t('cy.rr.bad', { n: rrBad.length }) }}</div>

    <template v-if="rr.page">
      <p class="muted small intro">{{ t('cy.rr.intro', { n: rr.page.rules.pool_minutes as number }) }}</p>
      <div v-for="card in RULE_CARDS" :key="card.key" class="card" :data-testid="'rr-card-' + card.key">
        <h3>{{ t('cy.rr.c.' + card.key) }}</h3>
        <p v-if="t('cy.rr.c.' + card.key + '_h') !== 'cy.rr.c.' + card.key + '_h'" class="muted small lead">{{ t('cy.rr.c.' + card.key + '_h') }}</p>
        <div class="groups" :class="{ many: card.groups.length > 1 }">
          <div v-for="(g, gi) in card.groups" :key="gi" class="group">
            <h4 v-if="g.key">{{ t('cy.rr.g.' + g.key) }}</h4>
            <template v-for="fld in g.fields" :key="fld.k">
              <label v-if="has(fld.k)" class="fld" :class="{ changed: rrChanged.includes(fld.k) }">
                <span>{{ t('cy.rr.f.' + fld.k) }}
                  <small class="muted">{{ t('cy.rr.range', { lo: rangeOf(fld.k)[0], hi: rangeOf(fld.k)[1] }) }}<template v-if="fld.k in defaults"> · {{ t('cy.rr.default', { v: shown(defaults[fld.k]) }) }}</template></small>
                  <small v-if="badBox(fld.k)" class="whyb" :data-testid="'rr-why-' + fld.k" :data-why="whyBad(fld.k)">{{ t('cy.rr.w.' + whyBad(fld.k)) }}</small></span>
                <input v-model.number="rr.flat[fld.k]" type="number" step="any" :min="rangeOf(fld.k)[0]" :max="rangeOf(fld.k)[1]" :class="{ blank: badBox(fld.k) }" :data-testid="'rr-f-' + fld.k" />
                <em>{{ fld.u ? t('cy.rr.u.' + fld.u) : '' }}</em>
              </label>
            </template>
          </div>
        </div>
        <p v-if="card.key === 'take'" class="note small" data-testid="rr-follow-max">{{ t('cy.rr.take_follow', { n: rr.page.follow_max }) }}</p>
        <div v-if="card.key === 'alike'" class="row wrap sim">
          <span class="small muted" data-testid="rr-sim" :data-n="rr.page.similar">{{ rr.page.similar_at ? t('cy.rr.sim_now', { t: ago(rr.page.similar_at), n: rr.page.similar }) : t('cy.rr.sim_never') }}</span>
          <button type="button" class="btn small" :disabled="simBusy" data-testid="rr-sim-run" @click="runSim">{{ t('cy.rr.sim_run') }}</button>
          <span v-if="simRan >= 0" class="small ok" data-testid="rr-sim-ran" :data-n="simRan">✓ {{ t('cy.rr.sim_ran', { n: simRan }) }}</span>
        </div>
      </div>

      <div class="card" data-testid="rr-fixed">
        <h3>{{ t('cy.rr.c.fixed') }}</h3>
        <p class="small">{{ t('cy.rr.fixed_travel') }}</p>
        <p class="small">{{ t('cy.rr.fixed_border') }}</p>
        <p class="small">{{ t('cy.rr.fixed_far') }}</p>
      </div>

      <div class="card" data-testid="rr-log">
        <h3>{{ t('cy.rr.log') }}</h3>
        <p v-if="!rr.page.log.length" class="muted small" data-testid="rr-log-none">{{ t('cy.rr.log_none') }}</p>
        <div v-for="(c, i) in rr.page.log" :key="i" class="logline small" data-testid="rr-log-line">
          <span class="muted">{{ fmtDateTime(c.at) }}<br />{{ c.by }}</span><span>{{ logLine(c) }}</span>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.rrf { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.row { display: flex; gap: 8px; align-items: center; }
.row.wrap { flex-wrap: wrap; }
.grow { flex: 1; min-width: 0; }
.ok { color: var(--ok); }
.intro, .lead { margin: 0; max-width: 980px; }
.lead { margin: -4px 0 8px; }
h3 { margin: 0 0 10px; font-size: 15px; }
h4 { margin: 0 0 2px; font-size: 13px; color: #5d4a3c; }
.groups { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 4px 28px; align-items: start; }
.group { min-width: 0; }
.groups.many .group { padding-top: 6px; }
.fld { display: grid; grid-template-columns: minmax(0, 1fr) 88px 44px; gap: 8px; align-items: center; padding: 7px 0; border-bottom: 1px solid var(--line); font-size: 14px; }
.fld span { display: grid; gap: 2px; }
.fld small { font-size: 12px; }
.fld em { font-style: normal; color: var(--muted); font-size: 13px; white-space: nowrap; }
.fld.changed span { font-weight: 600; }
.fld.changed input { border-color: #c98a2b; background: #fffaf0; }
input[type='number'] { font: inherit; padding: 5px 8px; border: 1px solid var(--line); border-radius: 6px; width: 100%; box-sizing: border-box; background: #fff; }
input.blank { border-color: #c0392b; outline: 1px solid #c0392b; }
.note { background: #f6f4ee; border-radius: 8px; padding: 8px 10px; margin: 10px 0 0; color: #5d5646; }
.sim { margin-top: 10px; }
.logline { display: grid; grid-template-columns: 132px minmax(0, 1fr); gap: 8px; padding: 6px 0; border-top: 1px solid var(--line); }
[data-testid='rr-fixed'] p { margin: 0 0 6px; color: #5d5646; }
.whyb { color: #c0392b; }
</style>
