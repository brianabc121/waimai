<script setup lang="ts">
// The weekly report (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.6): made every
// Monday morning, only for the owner to read.
import { onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { reasonText, storeWeekly, type AssistWeek } from './kb'

const props = defineProps<{ bid: number }>()
const cur = ref<AssistWeek | null>(null), weeks = ref<AssistWeek[]>([]), error = ref('')
onMounted(async () => {
  try { const r = await storeWeekly(props.bid); cur.value = r.current; weeks.value = r.weeks ?? [] } catch (e) { error.value = (e as Error).message }
})
const pct = (a: number, b: number) => b ? Math.round(a * 100 / b) + '%' : '—'
const reasons = (m: Record<string, number> | null | undefined) => Object.entries(m ?? {}).sort((a, b) => b[1] - a[1]).map(([k, n]) => `${reasonText(k)} ${n}`).join(' · ')
</script>

<template>
  <div class="kw" data-testid="weekly-tab">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <p class="small muted">{{ t('kb.w.sub') }}</p>
    <template v-for="(w, i) in [cur, ...weeks].filter(Boolean) as AssistWeek[]" :key="w.week + i">
      <section class="ox-panel kw-week" data-testid="weekly-week" :data-live="w.live || null">
        <div class="ox-panel-h"><h2>{{ w.live ? t('kb.w.now') : t('kb.w.of', { d: w.week }) }}</h2></div>
        <div class="as-stats">
          <div><b data-testid="weekly-cases">{{ w.cases }}</b><small>{{ t('kb.w.cases') }} · {{ t('kb.w.vs', { n: w.prev_cases }) }}</small></div>
          <div><b>{{ pct(w.direct, w.cases) }}</b><small>{{ t('kb.w.direct') }} · {{ t('kb.w.vs', { n: pct(w.prev_direct, w.prev_cases) }) }}</small></div>
        </div>
        <p class="kw-line" data-testid="weekly-learn">{{ t('kb.w.learn', { l: w.learned, u: w.updated, p: w.paused, b: w.blocked }) }}</p>
        <p v-if="reasons(w.paused_why)" class="small muted">{{ t('kb.ev.paused') }}：{{ reasons(w.paused_why) }}</p>
        <p v-if="reasons(w.blocked_why)" class="small muted">{{ t('kb.ev.blocked') }}：{{ reasons(w.blocked_why) }}</p>
        <h3>{{ t('kb.w.gaps') }}</h3>
        <p class="small muted">{{ t('kb.w.gaps_hint') }}</p>
        <p v-if="!w.gaps?.length" class="small muted">{{ t('kb.w.no_gaps') }}</p>
        <ol v-else class="kw-gaps">
          <li v-for="g in w.gaps" :key="g.question" data-testid="weekly-gap"><b>{{ g.question }}</b> <span class="small muted">{{ t('kb.w.gap_n', { n: g.count }) }}</span>
            <div v-if="g.examples?.length" class="small muted">“{{ g.examples.join('” “') }}”</div></li>
        </ol>
        <p v-if="w.offered" class="small muted">{{ t('kb.w.offers', { n: w.offered, o: w.ordered }) }}</p>
      </section>
    </template>
    <p v-if="!cur && !weeks.length && !error" class="ox-empty">{{ t('kb.w.empty') }}</p>
  </div>
</template>

<style>
.kw { display: grid; gap: 12px; }
.kw > p { margin: 0; }
.kw-week h3 { font-size: 15px; margin: 14px 0 2px; }
.kw-line { margin: 12px 0 4px; font-weight: 600; }
.kw-gaps { margin: 6px 0; padding-inline-start: 20px; display: grid; gap: 6px; }
</style>
