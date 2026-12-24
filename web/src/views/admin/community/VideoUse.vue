<script setup lang="ts">
// "用了多少" of the posts' long videos (docs/PLAZA_VIDEO_DESIGN.md §12): how
// many, how many hours, the room they take and about what that costs, how
// many came out, how long from picked to watchable, which ways they went,
// what stopped the rest and who sent most. To set the rules by.
import { computed, onMounted, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { bytesText, clock } from '../../../video/plan'
import { videoUse, type VideoUse } from './videos'

const SPANS = [7, 30, 90]
const days = ref(30), u = ref<VideoUse | null>(null), error = ref('')
let seq = 0
async function load() {
  const n = ++seq
  error.value = ''
  try { const got = await videoUse(days.value); if (n === seq) u.value = got } catch (e) { if (n === seq) error.value = communityError(e) }
}
onMounted(load)
watch(days, load)
const pct = (a: number, b: number) => b ? Math.round(a * 1000 / b) / 10 + '%' : '—'
const hours = (h: number) => h < 0.95 ? t('cy.vu.m', { n: Math.round(h * 60) }) : t('cy.vu.h', { n: h >= 100 ? Math.round(h) : Math.round(h * 10) / 10 })
const all = computed(() => u.value ? u.value.store + u.value.customer : 0)
const top = computed(() => Math.max(1, ...(u.value?.by_day ?? []).map(d => d.n)))
// every day of the span, those with none too, on the reader's clock
const line = computed(() => {
  const got = new Map((u.value?.by_day ?? []).map(d => [d.day, d]))
  const two = (n: number) => String(n).padStart(2, '0')
  return Array.from({ length: days.value }, (_, i) => {
    const d = new Date(); d.setDate(d.getDate() - (days.value - 1 - i))
    const day = `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`
    return got.get(day) ?? { day, n: 0, hours: 0, bytes: 0 }
  })
})
const short = (d: string) => d.slice(5).replace('-', '/')
</script>

<template>
  <section class="panel vu" data-testid="vd-use">
    <div class="top"><h2>{{ t('cy.vu') }}</h2>
      <span class="seg"><button v-for="d in SPANS" :key="d" type="button" :class="{ on: d === days }" :aria-pressed="d === days" :data-days="d" @click="days = d">{{ t('cy.vu.days', { n: d }) }}</button></span></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-if="u">
      <div class="tiles">
        <div class="tile"><span>{{ t('cy.vu.n') }}</span><b data-testid="vu-n">{{ all }}</b><small>{{ t('cy.vu.who', { s: u.store, c: u.customer }) }}</small></div>
        <div class="tile"><span>{{ t('cy.vu.ok') }}</span><b data-testid="vu-ok">{{ pct(u.ready, u.ready + u.failed) }}</b><small>{{ t('cy.vu.ok_s', { a: u.ready, b: u.failed, c: u.cancelled }) }}</small></div>
        <div class="tile"><span>{{ t('cy.vu.hours') }}</span><b>{{ hours(u.hours) }}</b><small>{{ t('cy.vu.sent', { size: bytesText(u.sent_bytes) }) }}</small></div>
        <div class="tile"><span>{{ t('cy.vu.wait') }}</span><b data-testid="vu-wait">{{ u.ready ? clock(u.wait_half) : '—' }}</b><small v-if="u.ready">{{ t('cy.vu.wait_s', { t: clock(u.wait_most) }) }}</small></div>
        <div class="tile"><span>{{ t('cy.vu.kept') }}</span><b data-testid="vu-kept">{{ bytesText(u.kept.bytes) }}</b><small>{{ t('cy.vu.kept_s', { n: u.kept.videos, h: hours(u.kept.hours), m: u.kept.small }) }}</small></div>
        <div class="tile"><span>{{ t('cy.vu.cost') }}</span><b>{{ u.kept.bytes && u.kept.usd < 0.01 ? t('cy.vu.usd0') : t('cy.vu.usd', { n: u.kept.usd.toFixed(2) }) }}</b><small>{{ t('cy.vu.cost_s') }}</small></div>
      </div>
      <p v-if="!all" class="muted">{{ t('cy.vu.none') }}</p>
      <template v-else>
        <div class="bars" role="img" :aria-label="t('cy.vu.by_day')">
          <div v-for="d in line" :key="d.day" class="bar" :title="t('cy.vu.tip', { day: short(d.day), n: d.n, h: hours(d.hours), size: bytesText(d.bytes) })"><span :style="{ height: d.n * 100 / top + '%' }"></span></div>
        </div>
        <div class="axis"><span>{{ short(line[0]?.day ?? '') }}</span><span>{{ t('cy.vu.by_day') }}</span><span>{{ short(line[line.length - 1]?.day ?? '') }}</span></div>
        <div class="two">
          <div><h3>{{ t('cy.vu.ways') }}</h3>
            <div class="scroll"><table class="data"><thead><tr><th v-for="k in ['way', 'n', 'ok', 'wait', 'speed']" :key="k">{{ t('cy.vu.c.' + k) }}</th></tr></thead>
              <tbody><tr v-for="w in u.routes" :key="w.route" data-testid="vu-way" :data-route="w.route"><td>{{ t('cy.vd.w.' + w.route) }}</td><td class="nw">{{ w.n }} <small class="muted">{{ pct(w.n, all) }}</small></td>
                <td>{{ pct(w.ready, w.ready + w.failed) }}</td><td>{{ w.ready ? clock(w.wait_half) : '—' }}</td><td>{{ w.speed ? w.speed.toFixed(1) + '×' : '—' }}</td></tr></tbody></table></div>
            <p class="muted small">{{ t('cy.vu.looked', { a: u.looked.pass, b: u.looked.doubt, c: u.looked.unlooked, d: u.looked.cleared }) }}</p></div>
          <div><h3>{{ t('cy.vu.faults') }}</h3>
            <p v-if="!u.faults.length" class="muted">{{ t('cy.vu.no_faults') }}</p>
            <div v-else class="scroll"><table class="data"><tbody><tr v-for="f in u.faults" :key="f.error" data-testid="vu-fault"><td>{{ t('cy.vd.e.' + f.error) }}<small v-if="f.detail" class="why">{{ f.detail }}</small></td><td class="num">{{ f.n }}</td></tr></tbody></table></div></div>
          <div><h3>{{ t('cy.vu.heavy') }}</h3>
            <div class="scroll"><table class="data"><tbody><tr v-for="(h, i) in u.heavy" :key="i" data-testid="vu-heavy"><td>{{ h.customer || h.store }} <small v-if="h.customer" class="muted">{{ t('cy.vd.customer') }}</small></td><td class="num">{{ t('cy.vu.items', { n: h.n }) }}</td><td class="num">{{ bytesText(h.bytes) }}</td></tr></tbody></table></div></div>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
.vu { background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 14px 16px; min-width: 0; display: grid; gap: 12px; }
.top { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; } h2 { font-size: 16px; margin: 0; } h3 { font-size: 14px; margin: 0 0 6px; } p { margin: 0; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; } .seg button { border: 0; background: #fff; color: var(--ink); padding: 5px 12px; font: inherit; font-size: 13px; cursor: pointer; } .seg button.on { background: var(--brand); color: #fff; }
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(165px, 1fr)); gap: 10px; }
.tile { display: grid; gap: 2px; align-content: start; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; min-width: 0; } .tile span, .tile small { color: var(--muted); font-size: 12.5px; line-height: 1.45; } .tile b { font-size: 21px; font-variant-numeric: tabular-nums; }
.bars { display: flex; align-items: flex-end; gap: 2px; height: 90px; border-bottom: 1px solid var(--line); } .bar { flex: 1; height: 100%; display: flex; align-items: flex-end; min-width: 0; } .bar span { width: 100%; background: var(--brand); border-radius: 2px 2px 0 0; } .bar:hover span { opacity: .7; }
.axis { display: flex; justify-content: space-between; color: var(--muted); font-size: 12px; margin-top: -8px; }
.two { display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px 24px; } .two > div { min-width: 0; display: grid; gap: 6px; align-content: start; }
.scroll { overflow-x: auto; } .num { text-align: end; white-space: nowrap; } .nw { white-space: nowrap; } .why { display: block; color: #8b5b1d; overflow-wrap: anywhere; max-width: 360px; }
</style>
