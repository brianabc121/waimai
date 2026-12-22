<script setup lang="ts">
// The weekly report (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.6): made every
// Monday morning, only for the owner to read. This week so far comes first
// and open; a bar for each week shows how much the assistant answered alone;
// the weeks before fold up under it.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { reasonText, storeWeekly, type AssistWeek } from './kb'

const props = defineProps<{ bid: number }>()
const cur = ref<AssistWeek | null>(null), weeks = ref<AssistWeek[]>([]), error = ref('')
onMounted(async () => {
  try { const r = await storeWeekly(props.bid); cur.value = r.current; weeks.value = r.weeks ?? [] } catch (e) { error.value = (e as Error).message }
})
const pct = (a: number, b: number) => b ? Math.round(a * 100 / b) + '%' : '—'
const share = (a: number, b: number) => b ? Math.round(a * 100 / b) : 0
const reasons = (m: Record<string, number> | null | undefined) => Object.entries(m ?? {}).sort((a, b) => b[1] - a[1]).map(([k, n]) => `${reasonText(k)} ${n}`).join(' · ')
const all = computed(() => [cur.value, ...weeks.value].filter(Boolean) as AssistWeek[])
// oldest on the left, this week on the right
const trend = computed(() => [...all.value].reverse().map(w => ({ w, p: share(w.direct, w.cases) })))
const day = (s: string) => s.slice(5)
// up or down against the week before: a number, a word for "the same"
const diff = (a: number, b: number) => a === b ? '' : (a > b ? '↑' : '↓') + Math.abs(a - b)
</script>

<template>
  <div class="kw" data-testid="weekly-tab">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <p class="small muted kw-sub">{{ t('kb.w.sub') }}</p>

    <section v-if="trend.length > 1 && trend.some(x => x.w.cases)" class="ox-panel kw-trend" data-testid="weekly-trend">
      <div class="ox-panel-h"><h2>{{ t('kb.w.direct') }}</h2><span class="small muted">{{ t('kb.w.trend', { n: trend.length }) }}</span></div>
      <div class="kw-bars">
        <div v-for="x in trend" :key="x.w.week" class="kw-bar" :class="{ live: x.w.live }" :title="`${x.w.week} · ${x.w.direct}/${x.w.cases}`">
          <div class="kw-col"><b>{{ x.w.cases ? x.p + '%' : '—' }}</b><i :style="{ '--p': Math.max(2, x.p) }"></i></div>
          <small>{{ x.w.live ? t('kb.w.now') : day(x.w.week) }}</small>
        </div>
      </div>
    </section>

    <details v-for="(w, i) in all" :key="w.week + i" class="ox-panel kw-week" data-testid="weekly-week" :data-live="w.live || null" :open="i === 0">
      <summary>
        <h2>{{ w.live ? t('kb.w.now') : t('kb.w.of', { d: w.week }) }}</h2>
        <span class="small muted kw-sum">{{ t('kb.w.cases') }} {{ w.cases }} · {{ t('kb.w.direct') }} {{ pct(w.direct, w.cases) }}</span>
      </summary>
      <div class="kw-tiles" data-testid="weekly-learn">
        <div class="kw-tile main"><span>{{ t('kb.w.cases') }}</span><b data-testid="weekly-cases">{{ w.cases }}</b>
          <small>{{ t('kb.w.vs', { n: w.prev_cases }) }}<em v-if="!w.live && diff(w.cases, w.prev_cases)" :class="w.cases > w.prev_cases ? 'up' : 'down'">{{ diff(w.cases, w.prev_cases) }}</em></small></div>
        <div class="kw-tile main"><span>{{ t('kb.w.direct') }}</span><b>{{ pct(w.direct, w.cases) }}</b>
          <small>{{ t('kb.w.vs', { n: pct(w.prev_direct, w.prev_cases) }) }}</small></div>
        <div class="kw-tile ok"><span>{{ t('kb.ev.learned') }}</span><b>{{ w.learned }}</b></div>
        <div class="kw-tile"><span>{{ t('kb.ev.updated') }}</span><b>{{ w.updated }}</b></div>
        <div class="kw-tile warn"><span>{{ t('kb.ev.paused') }}</span><b>{{ w.paused }}</b><small v-if="reasons(w.paused_why)">{{ reasons(w.paused_why) }}</small></div>
        <div class="kw-tile"><span>{{ t('kb.ev.blocked') }}</span><b>{{ w.blocked }}</b><small v-if="reasons(w.blocked_why)">{{ reasons(w.blocked_why) }}</small></div>
      </div>
      <div class="kw-gaps-h"><h3>{{ t('kb.w.gaps') }}</h3><span class="small muted">{{ t('kb.w.gaps_hint') }}</span></div>
      <p v-if="w.gaps_lost" class="small kw-none kw-lost" data-testid="weekly-gaps-lost">{{ t('kb.w.gaps_lost') }}</p>
      <p v-else-if="!w.gaps?.length" class="small muted kw-none">{{ t('kb.w.no_gaps') }}</p>
      <ol v-else class="kw-gaps">
        <li v-for="g in w.gaps" :key="g.question" data-testid="weekly-gap">
          <b class="kw-n">{{ t('kb.w.gap_n', { n: g.count }) }}</b>
          <div><div class="kw-q">{{ g.question }}</div>
            <div v-if="g.examples?.length" class="small muted">“{{ g.examples.join('” “') }}”</div></div>
        </li>
      </ol>
      <p v-if="w.offered" class="kw-offer small">{{ t('kb.w.offers', { n: w.offered, o: w.ordered }) }}</p>
    </details>
    <p v-if="!all.length && !error" class="ox-panel ox-empty">{{ t('kb.w.empty') }}</p>
  </div>
</template>

<style>
.kw { display: grid; gap: 12px; }
.kw-sub { margin: 0; }
/* how much it answered alone, one bar a week */
.kw-bars { display: grid; grid-auto-flow: column; grid-auto-columns: minmax(0, 120px); justify-content: space-around; gap: 10px; }
.kw-bar { display: grid; justify-items: center; gap: 6px; min-width: 0; }
/* the column is the 100%: the number sits on top of its bar */
.kw-col { height: 140px; width: 100%; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; gap: 4px; border-bottom: 1px solid var(--line); }
.kw-bar b { font-size: 13px; color: #6f5a4b; font-variant-numeric: tabular-nums; }
.kw-bar i { width: min(44px, 70%); height: calc((100% - 24px) * var(--p) / 100); background: #f2b89a; border-radius: 6px 6px 0 0; flex: none; }
.kw-bar.live i { background: var(--brand); } .kw-bar.live b { color: var(--brand); }
.kw-bar small { font-size: 12px; color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 100%; }
/* one week */
.kw-week > summary { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 12px; cursor: pointer; list-style: none; }
.kw-week > summary::-webkit-details-marker { display: none; }
.kw-week > summary::before { content: '›'; display: inline-block; color: var(--muted); font-size: 18px; line-height: 1; transition: transform .15s; }
.kw-week[open] > summary::before { transform: rotate(90deg); }
.kw-week > summary h2 { font-size: 18px; color: #2f1810; margin: 0; }
.kw-week[open] > summary .kw-sum { display: none; }
.kw-week[open] > summary { margin-bottom: 12px; }
.kw-tiles { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 10px; }
.kw-tile { background: #f7f1e7; border-radius: 10px; padding: 10px 12px; display: grid; gap: 2px; align-content: start; min-width: 0; }
.kw-tile span { font-size: 12.5px; color: #6f5a4b; }
.kw-tile b { font-size: 22px; color: #2f1810; font-variant-numeric: tabular-nums; line-height: 1.2; }
.kw-tile small { font-size: 12px; color: var(--muted); overflow-wrap: anywhere; }
.kw-tile em { font-style: normal; font-weight: 700; margin-inline-start: 6px; } .kw-tile em.up { color: #2f7a2a; } .kw-tile em.down { color: #b42318; }
.kw-tile.main b { font-size: 26px; }
.kw-tile.ok b { color: #2f7a2a; } .kw-tile.warn b { color: #a15c07; }
.kw-gaps-h { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; margin-top: 16px; }
.kw-gaps-h h3 { font-size: 15.5px; color: #2f1810; margin: 0; }
.kw-lost { color: #a3541b; }
.kw-none { margin: 6px 0 0; }
.kw-gaps { list-style: none; margin: 8px 0 0; padding: 0; display: grid; }
.kw-gaps li { display: grid; grid-template-columns: 64px minmax(0, 1fr); gap: 12px; align-items: center; padding: 9px 0; border-top: 1px solid var(--line); }
.kw-gaps li:first-child { border-top: 0; }
.kw-n { color: var(--brand); font-size: 16px; text-align: center; font-variant-numeric: tabular-nums; }
.kw-q { font-weight: 600; color: #2f1810; overflow-wrap: anywhere; }
.kw-offer { margin: 12px 0 0; padding: 8px 12px; background: #fdf3df; border-radius: 8px; color: #6b4a12; }
@media (max-width: 1099px) { .kw-tiles { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 599px) {
  .kw-tiles { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .kw-bars { gap: 4px; } .kw-col { height: 110px; }
  .kw-gaps li { grid-template-columns: 48px minmax(0, 1fr); gap: 8px; }
}
</style>
