<script setup lang="ts">
// Two numbers a day as two lines (the store's new followers and who let go,
// docs/FOLLOW_DESIGN.md GS73): 2px lines, the last day's value at each end
// when the two ends sit apart, a legend over the plot, a hairline that finds
// the day under the pointer (or the arrow keys) with both values in one
// tooltip, and the same numbers as a table.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { intlTag } from '../../i18n'

const props = defineProps<{
  days: { day: string; a: number; b: number }[]
  aLabel: string; bLabel: string; dayLabel: string
  tableLabel: string; chartLabel: string; title: string
}>()

// the two series' colours: checked against the panel's cream for colour-blind
// readers and contrast (the dataviz validator); text never wears them
const A = '#a02c20', B = '#257de0'
const H = 210, PAD = { l: 34, r: 46, t: 12, b: 24 }
const box = ref<HTMLElement | null>(null), W = ref(640)
// as wide as its place, whenever the plot is there (the table takes its place)
const fit = () => { if (box.value) W.value = Math.max(280, Math.round(box.value.clientWidth)) }
const ro = new ResizeObserver(fit)
watch(box, el => { ro.disconnect(); if (el) { fit(); ro.observe(el) } }, { flush: 'post' })
onBeforeUnmount(() => ro.disconnect())

// a round top for the axis: 1, 2 or 5 times a power of ten, in four steps
const top = computed(() => {
  const m = Math.max(4, ...props.days.map(d => Math.max(d.a, d.b)))
  const p = Math.pow(10, Math.floor(Math.log10(m / 4)))
  const step = [1, 2, 5, 10].map(k => k * p).find(s => s * 4 >= m) ?? 10 * p
  return step * 4
})
const ticks = computed(() => [0, 1, 2, 3, 4].map(i => top.value * i / 4))
const n = computed(() => props.days.length)
const x = (i: number) => PAD.l + (n.value > 1 ? i * (W.value - PAD.l - PAD.r) / (n.value - 1) : 0)
const y = (v: number) => PAD.t + (H - PAD.t - PAD.b) * (1 - v / top.value)
const line = (k: 'a' | 'b') => props.days.map((d, i) => `${x(i).toFixed(1)},${y(d[k]).toFixed(1)}`).join(' ')
const short = (day: string) => { const [, m, d] = day.split('-'); return `${Number(m)}/${Number(d)}` }
const long = (day: string) => new Date(day + 'T00:00:00').toLocaleDateString(intlTag(), { month: 'long', day: 'numeric', weekday: 'short' })
// the first day, the last, and about every tenth between, never two that touch
const marks = computed(() => {
  const last = n.value - 1, every = W.value < 420 ? 15 : 10, out: number[] = []
  for (let i = 0; i <= last; i++) if (i === 0 || i === last || (i % every === 0 && last - i >= every / 2)) out.push(i)
  return out
})
const end = computed(() => props.days[n.value - 1])
// the two ends too near each other: no value at the ends, the legend and the tooltip say it
const apart = computed(() => !!end.value && Math.abs(y(end.value.a) - y(end.value.b)) >= 16)

const at = ref(-1)
function move(e: PointerEvent) {
  const r = (e.currentTarget as SVGElement).getBoundingClientRect()
  const px = (e.clientX - r.left) * W.value / r.width
  at.value = Math.max(0, Math.min(n.value - 1, Math.round((px - PAD.l) * (n.value - 1) / (W.value - PAD.l - PAD.r))))
}
function key(e: KeyboardEvent) {
  if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
  e.preventDefault()
  const from = at.value < 0 ? n.value - 1 : at.value
  at.value = Math.max(0, Math.min(n.value - 1, from + (e.key === 'ArrowLeft' ? -1 : 1)))
}
const tipSide = computed(() => at.value >= 0 && x(at.value) > W.value * 0.62 ? 'l' : 'r')
const table = ref(false)
</script>

<template>
  <div class="tl" data-testid="trend">
    <div class="tl-top">
      <span class="tl-key"><i :style="{ background: A }"></i>{{ aLabel }}</span>
      <span class="tl-key"><i :style="{ background: B }"></i>{{ bLabel }}</span>
      <button type="button" class="tl-sw" data-testid="trend-table-toggle" @click="table = !table">{{ table ? chartLabel : tableLabel }}</button>
    </div>
    <div v-if="!table" ref="box" class="tl-plot">
      <svg :viewBox="`0 0 ${W} ${H}`" :width="W" :height="H" role="img" :aria-label="title" tabindex="0" data-testid="trend-svg"
        @pointermove="move" @pointerleave="at = -1" @keydown="key" @focus="at < 0 && (at = n - 1)" @blur="at = -1">
        <g class="grid">
          <template v-for="v in ticks" :key="v">
            <line :x1="PAD.l" :x2="W - PAD.r" :y1="y(v)" :y2="y(v)" />
            <text :x="PAD.l - 8" :y="y(v) + 4" text-anchor="end">{{ v }}</text>
          </template>
          <text v-for="i in marks" :key="'d' + i" :x="x(i)" :y="H - 6" :text-anchor="i === 0 ? 'start' : i === n - 1 ? 'end' : 'middle'">{{ short(days[i].day) }}</text>
        </g>
        <line v-if="at >= 0" class="cross" :x1="x(at)" :x2="x(at)" :y1="PAD.t" :y2="H - PAD.b" />
        <polyline :points="line('b')" fill="none" :stroke="B" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
        <polyline :points="line('a')" fill="none" :stroke="A" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
        <template v-if="end">
          <circle :cx="x(n - 1)" :cy="y(end.b)" r="4" :fill="B" class="dot" />
          <circle :cx="x(n - 1)" :cy="y(end.a)" r="4" :fill="A" class="dot" />
          <template v-if="apart">
            <text class="endv" :x="x(n - 1) + 9" :y="y(end.a) + 4">{{ end.a }}</text>
            <text class="endv" :x="x(n - 1) + 9" :y="y(end.b) + 4">{{ end.b }}</text>
          </template>
        </template>
        <template v-if="at >= 0 && at < n - 1">
          <circle :cx="x(at)" :cy="y(days[at].b)" r="4" :fill="B" class="dot" />
          <circle :cx="x(at)" :cy="y(days[at].a)" r="4" :fill="A" class="dot" />
        </template>
      </svg>
      <div v-if="at >= 0" class="tl-tip" :class="tipSide" :style="tipSide === 'r' ? { left: x(at) + 12 + 'px' } : { right: W - x(at) + 12 + 'px' }" data-testid="trend-tip">
        <div class="d">{{ long(days[at].day) }}</div>
        <div class="r"><i :style="{ background: A }"></i><b>{{ days[at].a }}</b><span>{{ aLabel }}</span></div>
        <div class="r"><i :style="{ background: B }"></i><b>{{ days[at].b }}</b><span>{{ bLabel }}</span></div>
      </div>
    </div>
    <div v-else class="tl-table" data-testid="trend-table">
      <table>
        <thead><tr><th>{{ dayLabel }}</th><th>{{ aLabel }}</th><th>{{ bLabel }}</th></tr></thead>
        <tbody><tr v-for="d in [...days].reverse()" :key="d.day"><td>{{ long(d.day) }}</td><td>{{ d.a }}</td><td>{{ d.b }}</td></tr></tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.tl-top { display: flex; align-items: center; gap: 16px; margin-bottom: 6px; font-size: 13px; color: #5b4636; }
.tl-key { display: inline-flex; align-items: center; gap: 6px; }
.tl-key i { width: 14px; height: 2px; border-radius: 1px; }
.tl-sw { margin-inline-start: auto; border: 0; background: none; font: inherit; font-size: 13px; color: var(--brand); cursor: pointer; padding: 2px 0; }
.tl-plot { position: relative; min-width: 0; }
/* left to right whatever the page's language: the text's start and end go by it (review bea0966 F30a-23) */
.tl-plot svg { direction: ltr; display: block; max-width: 100%; touch-action: pan-y; outline: none; }
.tl-plot svg:focus-visible { outline: 2px solid var(--brand); outline-offset: 2px; border-radius: 6px; }
.grid line { stroke: #eee3d2; stroke-width: 1; }
.grid text { font-size: 11px; fill: #8a7464; font-variant-numeric: tabular-nums; }
.cross { stroke: #cdbba6; stroke-width: 1; }
.dot { stroke: var(--card, #fffaf2); stroke-width: 2; }
.endv { font-size: 12px; font-weight: 700; fill: #3b1f14; font-variant-numeric: tabular-nums; }
.tl-tip { position: absolute; top: 8px; background: #fff; border: 1px solid var(--line); border-radius: 8px; box-shadow: 0 4px 14px rgba(59, 31, 20, .12);
  padding: 8px 10px; font-size: 12.5px; color: #3b1f14; pointer-events: none; white-space: nowrap; z-index: 2; }
.tl-tip .d { color: #7b6657; margin-bottom: 4px; }
.tl-tip .r { display: flex; align-items: center; gap: 6px; line-height: 1.6; }
.tl-tip .r i { width: 12px; height: 2px; border-radius: 1px; }
.tl-tip .r b { min-width: 18px; font-variant-numeric: tabular-nums; }
.tl-tip .r span { color: #7b6657; }
.tl-table { max-height: 232px; overflow: auto; }
.tl-table table { width: 100%; border-collapse: collapse; font-size: 13px; }
.tl-table th, .tl-table td { text-align: start; padding: 5px 8px; border-bottom: 1px solid var(--line); }
.tl-table th { position: sticky; top: 0; background: var(--card, #fffaf2); color: #7b6657; font-weight: 600; }
.tl-table td:not(:first-child), .tl-table th:not(:first-child) { text-align: end; font-variant-numeric: tabular-nums; }
</style>
