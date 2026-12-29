<script setup lang="ts">
// The chart of a pair (HL18–HL24): five ranges, the one picked last kept on
// this phone; our own SVG with the line in deep red over a gold area, the
// axis not from 0; hold (or hover) for a day; the same numbers as a table
// for copying and for screen readers; the range's high, low, average and
// change under it.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { changeClass, changeText, ccyName, dayText, loadHistory, RANGES, rates, saveRange, sig, shortDay, unitText, yearDay, type RateHistory, type RateRange } from '../../rates'

const props = defineProps<{ base: string; quote: string }>()
const h = ref<RateHistory | null>(null)
const failed = ref(false)
const loading = ref(false)
let asked = 0, of = ''
const at = ref(-1) // the day under the finger or the mouse (HL21)
async function load() {
  const n = ++asked
  loading.value = true
  failed.value = false
  // another range keeps the line on view until its own is in; another pair's
  // numbers under this one's names are wrong
  const pair = props.base + props.quote
  if (pair !== of) { h.value = null; at.value = -1; of = pair }
  try {
    const r = await loadHistory(props.base, props.quote, rates.range)
    if (n === asked) h.value = r
  } catch { if (n === asked) { failed.value = true; h.value = null } }
  finally { if (n === asked) loading.value = false }
}
watch(() => [props.base, props.quote, rates.range], load, { immediate: true })
function pickRange(r: RateRange) { saveRange(r) }

const unit = computed(() => h.value?.row?.unit ?? 1)
const pts = computed(() => h.value?.points ?? [])

// the plot's size follows its box
const box = ref<HTMLElement | null>(null)
const W = ref(600)
const H = computed(() => W.value >= 640 ? 280 : 200)
let ro: ResizeObserver | null = null
onMounted(() => {
  if (!box.value) return
  W.value = box.value.clientWidth || 600
  if (typeof ResizeObserver !== 'undefined') {
    ro = new ResizeObserver(es => { const w = es[0]?.contentRect.width; if (w) W.value = w })
    ro.observe(box.value)
  }
})
onBeforeUnmount(() => ro?.disconnect())

const PAD = { l: 2, r: 62, t: 12, b: 24 }
const scale = computed(() => {
  const v = pts.value.map(p => p.v)
  if (!v.length) return null
  let lo = Math.min(...v), hi = Math.max(...v)
  if (hi === lo) { hi *= 1.002; lo *= 0.998 }
  const pad = (hi - lo) * 0.08
  return { lo: lo - pad, hi: hi + pad, min: Math.min(...v), max: Math.max(...v) }
})
// the x axis goes by the dates, not by the points (HL19): a long gap is wide
const t0 = computed(() => pts.value.length ? Date.parse(pts.value[0].day) : 0)
const t1 = computed(() => pts.value.length ? Date.parse(pts.value[pts.value.length - 1].day) : 1)
const xOf = (day: string) => {
  const span = t1.value - t0.value || 1
  return PAD.l + ((Date.parse(day) - t0.value) / span) * (W.value - PAD.l - PAD.r)
}
const yOf = (v: number) => {
  const s = scale.value!
  return PAD.t + (1 - (v - s.lo) / (s.hi - s.lo)) * (H.value - PAD.t - PAD.b)
}
// the line breaks where the source had nothing for days (HL24)
const segs = computed(() => {
  if (!scale.value) return []
  const out: { x: number; y: number }[][] = []
  for (const p of pts.value) {
    if (p.gap || !out.length) out.push([])
    out[out.length - 1].push({ x: xOf(p.day), y: yOf(p.v) })
  }
  return out
})
// a day alone between two gaps has no line to be on: a dot
const dots = computed(() => segs.value.filter(s => s.length === 1).map(s => s[0]))
const linePath = computed(() => segs.value.filter(s => s.length > 1).map(s => s.map((p, i) => `${i ? 'L' : 'M'}${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join('')).join(''))
const areaPath = computed(() => {
  const base = (H.value - PAD.b).toFixed(1)
  return segs.value.filter(s => s.length > 1).map(s =>
    `M${s[0].x.toFixed(1)} ${base}` + s.map(p => `L${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join('') + `L${s[s.length - 1].x.toFixed(1)} ${base}Z`).join('')
})
const yTicks = computed(() => {
  const s = scale.value
  if (!s) return []
  // a rate that did not move has one line, not three on top of each other
  return (s.max === s.min ? [s.max] : [s.max, (s.max + s.min) / 2, s.min]).map(v => ({ y: yOf(v), text: sig(v * unit.value, 5) }))
})
// a year or five: a day is said with its year
const long = computed(() => h.value?.range === '1y' || h.value?.range === '5y')
const statDay = (d: string) => long.value ? yearDay(d) : shortDay(d)
const xTicks = computed(() => {
  const p = pts.value
  if (!p.length) return []
  const n = Math.min(W.value >= 640 ? 5 : 4, p.length)
  const out: { x: number; text: string; anchor: string }[] = []
  for (let i = 0; i < n; i++) {
    const k = n > 1 ? Math.round((i / (n - 1)) * (p.length - 1)) : 0
    const d = p[k].day
    out.push({ x: xOf(d), text: long.value ? d.slice(0, 7) : shortDay(d), anchor: i === 0 ? 'start' : i === n - 1 ? 'end' : 'middle' })
  }
  return out
})

function near(e: PointerEvent) {
  const el = box.value
  if (!el || !pts.value.length) return
  const x = e.clientX - el.getBoundingClientRect().left
  let best = 0, bd = Infinity
  pts.value.forEach((p, i) => { const d = Math.abs(xOf(p.day) - x); if (d < bd) { bd = d; best = i } })
  at.value = best
}
function down(e: PointerEvent) { (e.currentTarget as Element).setPointerCapture?.(e.pointerId); near(e) }
function leave() { at.value = -1 }
const tip = computed(() => {
  const p = pts.value[at.value]
  if (!p || !scale.value) return null
  const x = xOf(p.day), y = yOf(p.v)
  const left = Math.max(0, Math.min(x - 80, W.value - PAD.r - 150))
  return { x, y, left, day: dayText(p.day), text: `${unitText(unit.value)} ${ccyName(props.base)} = ${sig(p.v * unit.value, 5)} ${ccyName(props.quote)}` }
})
function key(e: KeyboardEvent) {
  const n = pts.value.length
  if (!n) return
  if (e.key === 'ArrowLeft') { at.value = at.value < 0 ? n - 1 : Math.max(0, at.value - 1); e.preventDefault() }
  else if (e.key === 'ArrowRight') { at.value = at.value < 0 ? n - 1 : Math.min(n - 1, at.value + 1); e.preventDefault() }
  else if (e.key === 'Escape') at.value = -1
}

// the table (HL23): newest first
const table = ref(false)
const rows = computed(() => pts.value.map((p, i) => ({ day: p.day, v: p.v, c: i ? (p.v / pts.value[i - 1].v - 1) * 100 : NaN })).reverse())
const label = computed(() => {
  const s = h.value?.stats
  if (!s || !s.count) return ''
  return `${ccyName(props.base)} → ${ccyName(props.quote)} · ${t('xr.hi')} ${sig(s.hi * unit.value, 5)} · ${t('xr.lo')} ${sig(s.lo * unit.value, 5)}`
})
</script>

<template>
  <section class="xr-card" data-testid="rate-chart">
    <h3>{{ t('xr.trend') }} <small>{{ t('xr.chart_note') }}</small></h3>
    <div class="xr-seg" role="group" :aria-label="t('xr.trend')">
      <button v-for="r in RANGES" :key="r" :class="{ on: rates.range === r }" :aria-pressed="rates.range === r" :data-testid="'rate-range-' + r" @click="pickRange(r)">{{ t('xr.r.' + r) }}</button>
    </div>
    <div ref="box" class="xr-plot" tabindex="0" :aria-label="label" @pointerdown="down" @pointermove="near" @pointerleave="leave" @pointerup="e => e.pointerType !== 'mouse' && leave()" @pointercancel="leave" @keydown="key" @blur="leave">
      <svg v-if="scale" :width="W" :height="H" role="img" :aria-label="label" data-testid="rate-plot">
        <defs><linearGradient id="xr-area" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="#f4cf73" stop-opacity=".45" /><stop offset="1" stop-color="#f4cf73" stop-opacity="0" /></linearGradient></defs>
        <g v-for="tk in yTicks" :key="tk.y">
          <line :x1="PAD.l" :x2="W - PAD.r + 4" :y1="tk.y" :y2="tk.y" stroke="#e8dccb" stroke-dasharray="3 4" />
          <text :x="W - PAD.r + 8" :y="tk.y + 4">{{ tk.text }}</text>
        </g>
        <path :d="areaPath" fill="url(#xr-area)" />
        <path :d="linePath" fill="none" stroke="#a02c20" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
        <circle v-for="d in dots" :key="'d' + d.x" :cx="d.x" :cy="d.y" r="2.5" fill="#a02c20" data-testid="rate-dot" />
        <text v-for="tk in xTicks" :key="tk.x" :x="tk.x" :y="H - 6" :text-anchor="tk.anchor">{{ tk.text }}</text>
        <g v-if="tip">
          <line :x1="tip.x" :x2="tip.x" :y1="PAD.t" :y2="H - PAD.b" stroke="#a02c20" stroke-dasharray="2 3" />
          <circle :cx="tip.x" :cy="tip.y" r="4.5" fill="#fff" stroke="#a02c20" stroke-width="2" />
        </g>
      </svg>
      <div v-else-if="loading" class="xr-empty" :style="{ height: H + 'px' }">{{ t('loading') }}</div>
      <div v-else class="xr-empty" data-testid="rate-chart-empty">{{ failed ? t('xr.load_failed') : t('xr.no_data') }} <button v-if="failed" class="xr-b" data-testid="rate-chart-retry" @click="load">{{ t('retry') }}</button></div>
      <div v-if="tip" class="xr-tip" :style="{ left: tip.left + 'px' }" data-testid="rate-tip"><small>{{ tip.day }}</small>{{ tip.text }}</div>
    </div>
    <div class="xr-chartfoot">
      <p class="xr-fine">{{ t('xr.chart_hold') }}<template v-if="h?.weekly"> {{ t('xr.weekly') }}</template></p>
      <button v-if="pts.length" class="xr-b ln" :aria-expanded="table" data-testid="rate-table-btn" @click="table = !table">{{ t(table ? 'xr.table_hide' : 'xr.table_show') }}</button>
    </div>
    <div v-if="table" class="xr-tablebox">
      <table class="xr-table" data-testid="rate-table">
        <thead><tr><th>{{ t('xr.col_day') }}</th><th>{{ unitText(unit) }} {{ ccyName(base) }} = {{ ccyName(quote) }}</th><th>{{ t('xr.col_change') }}</th></tr></thead>
        <tbody><tr v-for="r in rows" :key="r.day"><td>{{ yearDay(r.day) }}</td><td>{{ sig(r.v * unit, 5) }}</td><td :class="isNaN(r.c) ? '' : changeClass(r.c)">{{ isNaN(r.c) ? '' : changeText(r.c) }}</td></tr></tbody>
      </table>
    </div>
    <div v-if="h && h.stats.count" class="xr-stats" data-testid="rate-stats">
      <div><small>{{ t('xr.hi') }}</small><b>{{ sig(h.stats.hi * unit, 5) }}</b><i>{{ statDay(h.stats.hi_day) }}</i></div>
      <div><small>{{ t('xr.lo') }}</small><b>{{ sig(h.stats.lo * unit, 5) }}</b><i>{{ statDay(h.stats.lo_day) }}</i></div>
      <div><small>{{ t('xr.avg') }}</small><b>{{ sig(h.stats.avg * unit, 5) }}</b><i>{{ t('xr.days', { n: h.stats.count }) }}</i></div>
      <div><small>{{ t('xr.change') }}</small><b :class="changeClass(h.stats.change)">{{ changeText(h.stats.change) }}</b><i>{{ t('xr.since', { day: statDay(h.stats.from) }) }}</i></div>
    </div>
  </section>
</template>
