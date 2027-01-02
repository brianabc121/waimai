<script setup lang="ts">
// The industries in the jobs' second row on a computer
// (docs/JOBS_PAGE_DESIGN.md §3): "全部 18", 短工日历 when there are one-off jobs
// (gigs, docs/JOBS_RESEARCH_DESIGN.md §3), then those with jobs here, each
// with how many, as many as the row has room for; "更多" opens every one of
// them (#more). The one chosen is always in the row.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { locale, t } from '../../i18n'
import { indName } from '../../jobs'

const props = defineProps<{ inds: { code: string; n: number }[]; modelValue: string; gigs?: number; cal?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [ind: string]; more: []; cal: [] }>()
const total = computed(() => props.inds.reduce((a, i) => a + i.n, 0))
const root = ref<HTMLElement | null>(null)
const fits = ref(new Set<string>())

const GAP = 4
// every industry is laid out, those without room unseen, so their widths are known
function fit() {
  const el = root.value
  if (!el) return
  const width = new Map<string, number>()
  let room = el.clientWidth + GAP
  for (const b of el.querySelectorAll<HTMLElement>('button')) {
    if (b.dataset.ind) width.set(b.dataset.ind, b.offsetWidth + GAP)
    else room -= b.offsetWidth + GAP
  }
  const out = new Set<string>()
  if (props.modelValue) { out.add(props.modelValue); room -= width.get(props.modelValue) ?? 0 }
  for (const i of props.inds) {
    if (i.code === props.modelValue) continue
    room -= width.get(i.code) ?? 0
    if (room < 0) break
    out.add(i.code)
  }
  fits.value = out
}
let seen: ResizeObserver | null = null
onMounted(() => {
  fit()
  void document.fonts?.ready.then(fit)
  seen = new ResizeObserver(fit)
  if (root.value) seen.observe(root.value)
})
onBeforeUnmount(() => seen?.disconnect())
watch(() => [props.inds.map(i => i.code + i.n).join(), props.modelValue, props.gigs, props.cal, locale.value].join('|'), () => void nextTick(fit))
</script>

<template>
  <nav ref="root" class="jinds" :aria-label="t('jb.f.ind')" data-testid="jobs-inds">
    <button type="button" :class="{ on: !modelValue && !cal }" @click="emit('update:modelValue', '')">{{ t('jb.all') }}<small v-if="total">{{ total }}</small></button>
    <button v-if="gigs || cal" type="button" class="cal" :class="{ on: cal }" :aria-pressed="cal" data-testid="jobs-cal" data-help="jobs-cal" @click="emit('cal')">
      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6h16v14H4zM4 10.5h16M8 3.5v4M16 3.5v4" /></svg>{{ t('jb.cal') }}<small v-if="gigs">{{ gigs }}</small></button>
    <button v-for="i in inds" :key="i.code" type="button" :class="{ on: modelValue === i.code, out: !fits.has(i.code) }" :data-ind="i.code" @click="emit('update:modelValue', i.code)">{{ indName(i.code) }}<small v-if="i.n">{{ i.n }}</small></button>
    <button type="button" class="more" data-testid="jobs-all-inds" @click="emit('more')">{{ t('jb.inds_more') }} ›</button>
  </nav>
</template>

<style scoped>
.jinds { position: relative; flex: 1 1 0; min-width: 0; display: flex; gap: 4px; overflow: hidden; }
.jinds button { flex: none; border: 0; background: none; min-height: 0; color: #6f5a4b; font: inherit; font-size: 14px; line-height: 1.4; padding: 5px 12px; border-radius: 999px; white-space: nowrap; cursor: pointer; }
.jinds button:hover { background: rgba(251, 231, 179, .45); }
.jinds button:focus-visible { outline: 2px solid var(--red); outline-offset: -2px; }
.jinds small { color: #8a7462; font-size: 12px; margin-inline-start: 4px; }
.jinds .on, .jinds .on:hover { background: var(--gold-soft); color: var(--red-deep); font-weight: 700; }
.jinds .on small { color: inherit; font-weight: 500; }
.jinds .cal { display: inline-flex; align-items: center; gap: 5px; padding: 4px 11px; border: 1px solid #e3cfb3; background: #fff; color: var(--red); font-weight: 600; }
.jinds .cal.on { border-color: transparent; }
.jinds .cal small { margin-inline-start: 0; }
.jinds .more { color: var(--red); }
.jinds .out { position: absolute; visibility: hidden; }
</style>
