<script setup lang="ts">
// 常用电话 on the directory's first page (docs/YELLOW_PAGES_DESIGN.md HY3,
// HY60, 效果图 01): the platform's numbers for the country, then the city's
// own, each a name, a line and its number to call; the oldest check's day
// at the top, the warning against callers who say they are the embassy at
// the end. Beside the directory on a computer, under it on a phone.
import { computed } from 'vue'
import { intlTag, t } from '../../i18n'
import { langText, telOf, type YpHotline } from '../../yp'

const props = defineProps<{ list: YpHotline[] }>()
// the day as written (a date with no time): noon keeps it that day everywhere
const day = (d: string) => new Date(d + 'T12:00:00').toLocaleDateString(intlTag(), { month: 'numeric', day: 'numeric' })
const oldest = computed(() => props.list.map(h => h.checked_at).sort()[0] ?? '')
</script>

<template>
  <section class="card yhot" data-testid="yp-hotlines">
    <h4>
      <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M5 4h4l2 5-2.5 1.5a11 11 0 0 0 5 5L15 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2" /></svg>
      {{ t('yp.hot_h') }}<small v-if="oldest">{{ t('yp.hot_by', { d: day(oldest) }) }}</small>
    </h4>
    <a v-for="h in list" :key="h.id" class="it" :href="telOf(h.phone)" :aria-label="t('yp.hot_call', { n: h.phone })" data-testid="yp-hotline" :data-id="h.id">
      <b>{{ langText(h.names) }}</b>
      <small v-if="langText(h.notes)">{{ langText(h.notes) }}</small>
      <span class="n" dir="ltr">{{ h.phone }}<i aria-hidden="true">
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M5 4h4l2 5-2.5 1.5a11 11 0 0 0 5 5L15 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2" /></svg></i></span>
    </a>
    <p class="src">{{ t('yp.hot_note') }}</p>
  </section>
</template>

<style scoped>
.yhot { display: grid; gap: 0; padding: 12px 14px; }
.yhot h4 { margin: 0 0 6px; font-size: 15px; color: #2f1810; display: flex; gap: 6px; align-items: center; }
.yhot h4 small { margin-inline-start: auto; font-weight: 400; font-size: 11.5px; color: var(--muted); }
.it { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 1px 8px; align-items: center; padding: 8px 0; border-top: 1px solid #f1e6da;
  text-decoration: none; color: inherit; }
.it b { font-size: 13.5px; font-weight: 600; color: #2f1810; overflow-wrap: anywhere; }
.it small { grid-column: 1; font-size: 11.5px; color: var(--muted); line-height: 1.45; }
.it .n { grid-row: 1 / span 2; grid-column: 2; font-size: 15px; font-weight: 800; color: #a02c20; font-variant-numeric: tabular-nums;
  display: flex; gap: 6px; align-items: center; white-space: nowrap; }
.it .n i { width: 30px; height: 30px; border-radius: 50%; background: #a02c20; color: #fff; display: grid; place-items: center; font-style: normal; }
.it:hover b { text-decoration: underline; }
.src { margin: 6px 0 0; font-size: 11.5px; color: var(--muted); line-height: 1.55; }
</style>
