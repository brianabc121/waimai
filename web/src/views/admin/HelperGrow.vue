<script setup lang="ts">
// 成长, a tab of "系统 → 功能助手" (docs/HELPER_GROW_DESIGN.md §12, 第一批):
// what the helper keeps of what people do after looking something up
// (ZS51–ZS56), week by week; the week's report as it will be (ZS79), the last
// whole week against the one before; where 带我去 broke and where people said
// the button was not there; and (第二批) what it learned by night, the words
// and orders, HelperLearned; (第三批上) the answers it wrote there too, and
// what people want that the app does not have, HelperWishes; (第三批下) the
// weekly check, which stops the learning for a while when it came out worse
// (ZS78, HelperWeekly), the report filled in (ZS79), and the list for the
// people who write the code (ZS64, HelperFixes). Nothing here is money but
// the model's cost of all sides.
import { computed, ref, watch } from 'vue'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { usd } from './aiUsage'
import { fmtDateTime } from './util'
import HelperLearned from './HelperLearned.vue'
import HelperWishes from './HelperWishes.vue'
import HelperWeekly from './HelperWeekly.vue'
import HelperFixes from './HelperFixes.vue'
import { pct, type Grow, type GrowWeek, type Side } from './helperAdmin'

const props = defineProps<{ side: Side | '' }>()
const g = ref<Grow | null>(null), error = ref(''), busy = ref(false)
let turn = 0
async function load() {
  const n = ++turn
  busy.value = true
  try {
    const v = await get<Grow>(`/admin/helper/grow?side=${props.side}`)
    if (n === turn) { g.value = v; error.value = '' }
  } catch (e) { if (n === turn) error.value = (e as Error).message } finally { if (n === turn) busy.value = false }
}
watch(() => props.side, load, { immediate: true })

// the report: the last whole week, against the one before it
const last = computed(() => g.value && g.value.weeks.length >= 2 ? g.value.weeks[g.value.weeks.length - 2] : null)
const before = computed(() => g.value && g.value.weeks.length >= 3 ? g.value.weeks[g.value.weeks.length - 3] : null)
const rate = (a: number, b: number) => b ? a / b : 0
// dir: how it went since the week before; good: whether that is good
interface Line { k: string; now: string; was: string; dir: 0 | 1 | -1; good: boolean }
function line(k: string, f: (w: GrowWeek) => number, asRate = false, good: 1 | -1 = 1): Line {
  const a = last.value, b = before.value
  if (!a) return { k, now: '', was: '', dir: 0, good: true }
  const show = (w: GrowWeek | null) => w ? (asRate ? Math.round(f(w) * 100) + '%' : String(f(w))) : '—'
  const d = b ? f(a) - f(b) : 0
  return { k, now: show(a), was: show(b), dir: !b || d === 0 ? 0 : d > 0 ? 1 : -1, good: d * good > 0 }
}
const report = computed<Line[]>(() => [
  line('asks', w => w.asks),
  line('found', w => rate(w.found, w.asks), true),
  line('sure', w => rate(w.sure, w.asks), true),
  line('model', w => w.model, false, -1),
  line('card', w => w.card),
  line('missed', w => w.missed, false, -1),
  line('taught_yes', w => w.taught_yes),
  line('wrong', w => w.wrong, false, -1),
  line('support', w => w.support, false, -1),
  line('walk_done', w => rate(w.walk_done, w.walks), true),
  line('learned', w => w.learned),
  line('promoted', w => w.promoted),
  line('withdrawn', w => w.withdrawn, false, -1),
  line('held', w => w.held, false, -1),
])
const cost = computed(() => last.value?.cost_usd == null ? '' : usd(last.value.cost_usd) + (before.value?.cost_usd == null ? '' : ' / ' + usd(before.value.cost_usd)))
// the learning stopped for a while (ZS78): the platform looked, and goes on
const resuming = ref(false)
async function resume() {
  if (resuming.value) return
  resuming.value = true
  try {
    await post('/admin/helper/learn/resume')
    await changed()
  } catch (e) { error.value = (e as Error).message } finally { resuming.value = false }
}
const worseOf = (ws: string[] | undefined) => (ws ?? []).map(w => t('ad.fh.wk.w.' + w)).join('、')
// what stopped it, of the check that did: the last one may be fine (review 1184f67 F31-18)
const frozenWhy = computed(() => worseOf(g.value?.frozen_why))
// something done on one card changes what the others show (F31-10)
interface Card { load: () => Promise<void> }
const learned = ref<Card | null>(null), wishes = ref<Card | null>(null), fixes = ref<Card | null>(null)
async function changed(by: Card | null = null) {
  await Promise.all([load(), ...[learned.value, wishes.value, fixes.value].filter(x => x && x !== by).map(x => x!.load())])
}
const weeks = computed(() => [...(g.value?.weeks ?? [])].reverse())
const keysOf = (m: Record<string, number> | undefined) => Object.keys(m ?? {}).sort()
// the banner: when it learns, and what the last learning did
const banner = computed(() => {
  const v = g.value
  if (!v) return ''
  let s = v.learning ? t('ad.fh.g.learning', { at: v.learn_at }) : t('ad.fh.g.keeping')
  const r = v.last_run
  if (v.learning && r) {
    s += r.ended_at ? t('ad.fh.g.last_run', { d: r.day, n: (r.counts.word ?? 0) + (r.counts.order ?? 0) + (r.counts.card ?? 0) + (r.counts.tip ?? 0), h: Object.values(r.held ?? {}).reduce((a, b) => a + b, 0), w: (r.counts.withdrawn ?? 0) + (r.counts.faded ?? 0) })
      : t('ad.fh.g.running', { d: fmtDateTime(r.started_at) })
  }
  return s + (v.since ? t('ad.fh.g.since', { d: fmtDateTime(v.since) }) : '')
})
</script>

<template>
  <div class="fh-grow" data-testid="fh-grow">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="g">
      <div v-if="g.frozen" class="banner bad fh-frozen" data-testid="fh-grow-frozen">
        <span>{{ frozenWhy ? t('ad.fh.wk.frozen', { w: frozenWhy }) : t('ad.fh.wk.frozen_any') }}</span>
        <button class="btn small" :disabled="resuming" data-testid="fh-grow-resume" @click="resume">{{ t('ad.fh.wk.resume') }}</button>
      </div>
      <div class="banner" data-testid="fh-grow-learning">{{ banner }}</div>

      <div class="card" data-testid="fh-grow-report">
        <div class="head"><h3>{{ t('ad.fh.g.report') }}</h3><span v-if="last" class="muted small">{{ t('ad.fh.g.week_of', { d: last.week }) }}</span></div>
        <p class="muted small">{{ t('ad.fh.g.report_hint') }}</p>
        <table class="data">
          <thead><tr><th></th><th class="right">{{ t('ad.fh.g.this') }}</th><th class="right">{{ t('ad.fh.g.before') }}</th></tr></thead>
          <tbody><tr v-for="r in report" :key="r.k" :data-testid="'fh-grow-r-' + r.k"><td>{{ t('ad.fh.g.k.' + r.k) }}</td>
            <td class="right"><b>{{ r.now }}</b> <span v-if="r.dir" :class="r.good ? 'fh-good' : 'fh-bad'">{{ r.dir > 0 ? '▲' : '▼' }}</span></td><td class="right muted">{{ r.was }}</td></tr>
            <tr v-if="cost" data-testid="fh-grow-r-cost"><td>{{ t('ad.fh.g.k.cost') }}</td><td colspan="2" class="right">{{ cost }}</td></tr></tbody>
        </table>
        <div class="fh-report-more">
          <div data-testid="fh-grow-r-wishes"><b class="small">{{ t('ad.fh.g.top_wishes') }}</b>
            <div v-if="!g.top_wishes.length" class="muted small">{{ t('ad.fh.wi.empty') }}</div>
            <div v-for="w in g.top_wishes" :key="w.id" class="small">{{ w.phrase }} <span class="muted">· {{ t('ad.fh.fx.people', { n: Math.round(w.people) }) }}</span></div></div>
          <div class="small" data-testid="fh-grow-r-fixes"><b>{{ t('ad.fh.g.fixes_new') }}</b> {{ g.fixes_new }}</div>
          <div class="small" data-testid="fh-grow-r-check"><b>{{ t('ad.fh.g.check') }}</b>
            {{ !g.weekly ? t('ad.fh.wk.none') : g.weekly.check.worse.length ? t('ad.fh.wk.worse', { w: worseOf(g.weekly.check.worse) }) : t('ad.fh.wk.fine_short') }}</div>
        </div>
      </div>

      <HelperWeekly :weekly="g.weekly" @ran="changed()" />
      <HelperLearned ref="learned" :side="side" @ran="changed(learned)" />
      <HelperWishes ref="wishes" :side="side" @ran="changed(wishes)" />
      <HelperFixes ref="fixes" :side="side" />

      <div class="card flush">
        <div class="head"><h3>{{ t('ad.fh.g.weeks') }}</h3></div>
        <table class="data" data-testid="fh-grow-weeks">
          <thead><tr><th>{{ t('ad.fh.g.week') }}</th><th class="right">{{ t('ad.fh.g.k.asks') }}</th><th class="right">{{ t('ad.fh.g.k.found') }}</th>
            <th class="right">{{ t('ad.fh.g.k.missed') }}</th><th class="right">{{ t('ad.fh.g.k.picks') }}</th><th class="right">{{ t('ad.fh.g.k.unpicked') }}</th>
            <th class="right">{{ t('ad.fh.g.k.taught') }}</th><th class="right">{{ t('ad.fh.g.k.wrong') }}</th><th class="right">{{ t('ad.fh.g.k.support') }}</th>
            <th class="right">{{ t('ad.fh.g.k.walks') }}</th><th class="right">{{ t('ad.fh.g.k.walk_missing') }}</th><th v-if="!side" class="right">{{ t('ad.fh.c.cost') }}</th></tr></thead>
          <tbody><tr v-for="w in weeks" :key="w.week" data-testid="fh-grow-week"><td>{{ w.week }}</td><td class="right">{{ w.asks }}</td>
            <td class="right">{{ pct(w.found, w.asks) }}</td><td class="right">{{ w.missed }}</td><td class="right">{{ w.picks }}</td><td class="right">{{ w.unpicked }}</td>
            <td class="right">{{ w.taught_yes }} / {{ w.taught_no }} / {{ w.taught_seen }}</td><td class="right">{{ w.wrong }}</td><td class="right">{{ w.support }}</td>
            <td class="right">{{ w.walks }}</td><td class="right">{{ w.walk_missing }}</td><td v-if="!side" class="right">{{ w.cost_usd == null ? '—' : usd(w.cost_usd) }}</td></tr></tbody>
        </table>
        <p class="muted small fh-pad">{{ t('ad.fh.g.taught_cols') }}</p>
      </div>

      <div class="fh-kpis">
        <div v-for="part in [{ k: 'ended', m: g.ended }, { k: 'wrong', m: g.wrong }, { k: 'taught', m: g.taught }]" :key="part.k" class="card" :data-testid="'fh-grow-' + part.k">
          <h3>{{ t('ad.fh.g.c.' + part.k) }}</h3>
          <div v-if="!keysOf(part.m).length" class="muted small">{{ t('ad.fh.nothing') }}</div>
          <div v-for="k in keysOf(part.m)" :key="k" class="fh-why"><span>{{ t('ad.fh.g.' + part.k + '.' + k) }}</span><b>{{ part.m[k] }}</b></div>
        </div>
      </div>

      <div v-for="part in [{ k: 'broken', rows: g.broken }, { k: 'no_button', rows: g.no_button }]" :key="part.k" class="card flush">
        <div class="head"><h3>{{ t('ad.fh.g.' + part.k) }}</h3></div>
        <p class="muted small fh-pad">{{ t('ad.fh.g.' + part.k + '_hint') }}</p>
        <div v-if="!part.rows.length" class="muted small fh-pad">{{ t('ad.fh.nothing') }}</div>
        <table v-else class="data" :data-testid="'fh-grow-' + part.k">
          <thead><tr><th>{{ t('ad.fh.h.entry') }}</th><th v-if="part.k === 'broken'">{{ t('ad.fh.g.anchor') }}</th><th class="right">{{ t('ad.fh.g.n') }}</th><th class="right">{{ t('ad.fh.h.people') }}</th></tr></thead>
          <tbody><tr v-for="r in part.rows" :key="r.side + r.entry + (r.anchor ?? '')"><td><b>{{ r.title }}</b><div class="muted small">{{ t('ad.fh.side.' + r.side) }}</div></td>
            <td v-if="part.k === 'broken'"><code>{{ r.anchor || '—' }}</code></td><td class="right">{{ r.n }}</td><td class="right">{{ r.people }}</td></tr></tbody>
        </table>
      </div>
    </template>
    <div v-else-if="busy" class="card muted">…</div>
  </div>
</template>

<style scoped>
.fh-grow { display: flex; flex-direction: column; gap: 12px; }
.fh-good { color: #2a6b3a; font-size: 11px; }
.fh-bad { color: #a02c20; font-size: 11px; }
.fh-pad { padding: 0 12px; }
.fh-frozen { display: flex; gap: 10px; align-items: center; justify-content: space-between; flex-wrap: wrap; }
.fh-report-more { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 8px; margin-top: 10px; }
</style>
