<script setup lang="ts">
// The frames of a post's long video (docs/PLAZA_VIDEO_DESIGN.md §10.3, 效果图
// 06): half an hour is looked through in some seconds, what the model marked
// in red, and a press on a frame plays from there.
import { computed, ref, watch } from 'vue'
import { t } from '../../../i18n'
import { clock } from '../../../video/plan'
import type { ModVideo } from './community'

// now: where the player is
const props = defineProps<{ video: ModVideo; now: number }>()
const emit = defineEmits<{ go: [at: number] }>()

const PAGE = 24
const show = ref<'all' | 'third' | 'marks'>('all'), page = ref(0)
const g = computed(() => props.video.grid)
const each = computed(() => g.value.times.length > 1 ? Math.round(g.value.times[1] - g.value.times[0]) : 10)
// a frame is marked when it is the one nearest to what the model saw
const nearest = (at: number) => g.value.times.reduce((b, x, i, l) => Math.abs(x - at) < Math.abs(l[b] - at) ? i : b, 0)
const notes = computed(() => {
  const m = new Map<number, string>()
  if (g.value.times.length) for (const k of props.video.marks) { const i = nearest(k.t); m.set(i, [m.get(i), k.note].filter(Boolean).join('；')) }
  return m
})
const list = computed(() => g.value.times.map((at, i) => ({ at, i })).filter(f => show.value === 'all' || (show.value === 'third' ? f.i % 3 === 0 : notes.value.has(f.i))))
const pages = computed(() => Math.max(1, Math.ceil(list.value.length / PAGE)))
const here = computed(() => list.value.slice(page.value * PAGE, (page.value + 1) * PAGE))
const playing = computed(() => g.value.times.length ? nearest(props.now) : -1)
watch(show, () => { page.value = 0 })
watch(() => props.video.id, () => { show.value = 'all'; page.value = 0 })
// a frame's place on its sheet
function look(i: number) {
  const { cols, rows, cell_w, cell_h } = g.value, n = cols * rows, k = i % n
  const x = k % cols, y = Math.floor(k / cols)
  return {
    aspectRatio: `${cell_w} / ${cell_h}`, backgroundImage: `url("${props.video.sheets[Math.floor(i / n)] ?? ''}")`, backgroundSize: `${cols * 100}% ${rows * 100}%`,
    backgroundPosition: `${cols > 1 ? x * 100 / (cols - 1) : 0}% ${rows > 1 ? y * 100 / (rows - 1) : 0}%`,
  }
}
const said = computed(() => {
  const v = props.video
  if (v.verdict === 'pass' || v.verdict === 'off') return t('cy.vf.' + v.verdict, { n: g.value.times.length })
  if (v.verdict === 'error' || !v.verdict) return t('cy.vf.error')
  return t('cy.vf.said', { n: g.value.times.length, m: v.marks.length || 1 })
})
</script>

<template>
  <div class="card vf" data-testid="cyq-frames" :data-n="g.times.length">
    <div class="says" :class="{ warn: ['suspect', 'violation'].includes(video.verdict) }" data-testid="cyq-frames-ai">
      <b>{{ said }}</b>
      <template v-if="video.marks.length"><button v-for="m in video.marks" :key="m.t + m.note" type="button" class="mk" data-testid="cyq-mark" :data-at="m.t" @click="emit('go', m.t)"><u>{{ clock(m.t) }}</u> {{ m.note }}</button></template>
      <span v-else-if="video.reason">{{ video.reason }}</span>
      <small class="muted">{{ t('cy.vf.no_sound') }}</small>
    </div>
    <template v-if="g.times.length">
      <div class="line"><small class="muted">{{ t('cy.vf.hint') }}</small><small v-if="pages > 1" class="muted">{{ t('cy.vf.page', { a: page + 1, b: pages }) }}</small></div>
      <div class="frames" :class="{ tall: g.cell_h > g.cell_w }">
        <button v-for="f in here" :key="f.i" type="button" class="fr" :class="{ mark: notes.has(f.i), on: f.i === playing }" :style="look(f.i)" :title="notes.get(f.i)"
          data-testid="cyq-frame" :data-at="Math.round(f.at)" :data-mark="notes.has(f.i) || undefined" @click="emit('go', f.at)"><b>{{ clock(f.at) }}</b></button>
      </div>
      <!-- every sheet at once: their addresses do not last as long as the page is open -->
      <img v-for="s in video.sheets" :key="s" :src="s" alt="" hidden />
      <div class="line">
        <div class="seg">
          <button type="button" :class="{ on: show === 'all' }" @click="show = 'all'">{{ t('cy.vf.each', { n: each }) }}</button>
          <button v-if="g.times.length > PAGE" type="button" :class="{ on: show === 'third' }" data-testid="cyq-frames-third" @click="show = 'third'">{{ t('cy.vf.each', { n: each * 3 }) }}</button>
          <button v-if="notes.size" type="button" :class="{ on: show === 'marks' }" data-testid="cyq-frames-marks" @click="show = 'marks'">{{ t('cy.vf.marks', { n: notes.size }) }}</button>
        </div>
        <div v-if="pages > 1" class="turn">
          <button type="button" class="btn small" :disabled="page === 0" @click="page--">{{ t('cy.vf.prev') }}</button>
          <button type="button" class="btn small" :disabled="page >= pages - 1" data-testid="cyq-frames-next" @click="page++">{{ t('cy.vf.next') }}</button>
        </div>
      </div>
    </template>
    <p v-else class="muted small none">{{ t('cy.vf.none') }}</p>
  </div>
</template>

<style scoped>
.vf { display: grid; gap: 10px; }
.says { display: grid; gap: 4px; justify-items: start; background: #f6f2ec; border-radius: 8px; padding: 8px 12px; font-size: 13.5px; line-height: 1.6; }
.says.warn { background: #fdf0d5; }
.mk { border: 0; background: none; padding: 0; font: inherit; color: var(--ink); cursor: pointer; text-align: start; }
.mk u { color: var(--bad); font-weight: 600; text-decoration: none; font-variant-numeric: tabular-nums; margin-inline-end: 4px; }
.line { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 8px; }
.frames { display: grid; grid-template-columns: repeat(auto-fill, minmax(112px, 1fr)); gap: 8px; }
.frames.tall { grid-template-columns: repeat(auto-fill, minmax(76px, 1fr)); }
.fr { position: relative; border: 0; padding: 0; border-radius: 6px; background-color: #2b1d16; background-repeat: no-repeat; cursor: pointer; overflow: hidden; }
.fr b { position: absolute; inset-inline-start: 4px; bottom: 4px; font-size: 11.5px; font-weight: 600; color: #fff; background: rgba(0, 0, 0, .65); border-radius: 4px; padding: 0 5px; line-height: 17px; font-variant-numeric: tabular-nums; }
.fr.on { outline: 2px solid var(--brand); outline-offset: 1px; }
.fr.mark { outline: 3px solid var(--bad); outline-offset: 1px; } .fr.mark b { background: var(--bad); }
.fr:focus-visible { outline: 3px solid #2f6fd6; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; flex-wrap: wrap; }
.seg button { border: 0; border-inline-end: 1px solid var(--line); background: none; color: var(--ink); padding: 5px 12px; cursor: pointer; font: inherit; font-size: 13px; }
.seg button:last-child { border-inline-end: 0; } .seg button.on { background: var(--brand); color: #fff; }
.turn { display: flex; gap: 6px; } .none { margin: 0; }
</style>
