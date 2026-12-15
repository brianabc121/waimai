<script setup lang="ts">
// 学习进度 (docs/TRAINING_DESIGN.md §6.4, 效果图 05): the people of the store
// down the side, the manuals they must learn across the top, how far each
// got in the cells. A column's people who have not finished can be reminded,
// once a day; a cell opens the person's record of that manual.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, post } from '../../api'
import { intlTag, locale, t } from '../../i18n'
import { errText, trainingBase, type TBoard, type TCell, type TColumn, type TDetail, type TPerson } from '../../training'
import './dueStrings'
import './checkStrings'

const props = defineProps<{ bid: number; viewing?: boolean }>()
const base = trainingBase(props.bid)
const board = ref<TBoard | null>(null)
const error = ref(''), note = ref(''), busy = ref(0)
async function load() {
  try { board.value = await get<TBoard>(`${base}/progress`); error.value = '' } catch (e) { error.value = errText(e) }
}
onMounted(load)

const view = ref<'person' | 'manual'>('person')
const postRef = ref('')
const people = computed(() => (board.value?.people ?? []).filter(p => !postRef.value || p.posts.includes(postRef.value))
  // those with a must first, so a big store's table starts with who matters
  .slice().sort((a, b) => Number(!Object.keys(a.cells).length) - Number(!Object.keys(b.cells).length)))
const exportHref = computed(() => `/api/v1${base}/progress?format=xlsx&lang=${locale.value}`)

const md = (iso: string) => { const [, m, d] = iso.slice(0, 10).split('-'); return `${m}-${d}` }
// a time (done_at) on this device's own day, as the cell's tip shows it;
// md stays for a date (due_on) (review 5b80f72 F09a-18)
const mdAt = (iso: string) => { const x = new Date(iso); return `${String(x.getMonth() + 1).padStart(2, '0')}-${String(x.getDate()).padStart(2, '0')}` }
const day = (iso: string | null) => iso ? new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' }) : ''
const mins = (s: number) => t('trn.pg.min', { n: Math.max(1, Math.round(s / 60)) })
const cellOf = (p: TPerson, m: TColumn): TCell | undefined => p.cells[String(m.id)]
// learned and checked ✓✓, learned and waiting for the check (gold), sent
// back by the trainer, reading an important update again (§6.4, §6.7, §6.8)
function cellClass(c?: TCell) {
  if (!c) return 'none'
  if (c.state === 'done') return c.check === 'ok' ? 'checked' : c.check === 'wait' ? 'wait' : 'done'
  return c.overdue ? 'late' : c.check === 'not_yet' ? 'notyet' : c.state
}
function cellTitle(c: TCell | undefined, m: TColumn) {
  if (!c) return t('trn.pg.s.none')
  const quiz = c.quiz_best !== null && c.quiz_best !== undefined ? ' · ' + t('trn.q.best', { n: c.quiz_best }) : ''
  if (c.state === 'done') return (c.check === 'ok' ? t('trn.so.s.checked') : c.check === 'wait' ? t('trn.so.s.wait') : t('trn.pg.s.done')) + ' ' + day(c.done_at) + quiz
  const s = c.check === 'not_yet' ? t('trn.so.not_yet_state') : c.again ? t('trn.up.state') : c.state === 'at' ? t('trn.pg.s.at', { a: c.seen, b: m.steps }) : t('trn.pg.s.new')
  return (c.overdue ? t('trn.pg.s.overdue') + ' · ' : '') + s + (c.due_on ? ' · ' + t('trn.pg.due', { day: md(c.due_on) }) : '') + quiz
}

async function nudge(m: TColumn) {
  busy.value = m.id; error.value = ''; note.value = ''
  try {
    const r = await post<{ people: number }>(`${base}/manuals/${m.id}/nudge`)
    note.value = t('trn.pg.nudge_ok', { n: r.people })
    await load()
  } catch (e) { error.value = errText(e) } finally { busy.value = 0 }
}

// one person's record of one manual
const detail = reactive<{ open: boolean; d: TDetail | null; col: TColumn | null }>({ open: false, d: null, col: null })
async function open(p: TPerson, m: TColumn) {
  Object.assign(detail, { open: true, d: null, col: m })
  try { detail.d = await get<TDetail>(`${base}/progress/${m.id}/${p.user_id}`) } catch (e) { detail.open = false; error.value = errText(e) }
}
const pct = (m: TColumn) => m.must ? Math.round(m.done / m.must * 100) : 0
</script>

<template>
  <div class="trp" data-testid="training-progress">
    <div v-if="note" class="banner ok" data-testid="progress-note">{{ note }}</div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <section v-if="board" class="ox-panel">
      <div class="ox-tools">
        <div class="ox-chips">
          <button :class="{ on: view === 'person' }" data-view="person" @click="view = 'person'">{{ t('trn.pg.by_person') }}</button>
          <button :class="{ on: view === 'manual' }" data-view="manual" @click="view = 'manual'">{{ t('trn.pg.by_manual') }}</button>
        </div>
        <select v-if="view === 'person' && board.posts.length" v-model="postRef" data-testid="progress-post">
          <option value="">{{ t('trn.pg.all_posts') }}</option>
          <option v-for="x in board.posts" :key="x.ref" :value="x.ref">{{ x.name || t('trn.post.' + x.ref) }}</option></select>
        <a v-if="board.manuals.length" class="btn small trp-export" :href="exportHref" download data-testid="progress-export">{{ t('trn.pg.export') }}</a>
      </div>
      <div v-if="!board.manuals.length" class="ox-empty" data-testid="progress-empty">{{ t('trn.pg.empty') }}</div>

      <div v-else-if="view === 'person'" class="ox-scroll">
        <table class="data trp-grid">
          <thead><tr>
            <th class="trp-who">{{ t('trn.pg.staff') }}</th>
            <th v-for="m in board.manuals" :key="m.id" class="trp-col" :data-col="m.id">
              <span class="trp-t" :title="m.title">{{ m.title }}</span>
              <span class="small muted">{{ m.done }}/{{ m.must }}<template v-if="m.overdue"> · <b class="trp-red">{{ m.overdue }}</b></template></span>
              <span v-if="m.signoff" class="small muted" data-testid="col-checked">✓✓ {{ m.checked }}/{{ m.done }}</span>
              <button v-if="!viewing && m.done < m.must" class="btn small link" data-act="nudge" :disabled="!m.nudgable || busy === m.id" @click="nudge(m)">
                {{ m.nudgable ? t('trn.pg.nudge') : t('trn.pg.nudged') }}</button>
            </th></tr></thead>
          <tbody>
            <tr v-for="p in people" :key="p.user_id" data-testid="progress-row" :data-user="p.user_id">
              <td class="trp-who"><b>{{ p.name }}</b><br /><span class="small muted">{{ t('role.' + p.role) }}</span></td>
              <td v-for="m in board.manuals" :key="m.id" class="trp-cell" :class="cellClass(cellOf(p, m))" :data-col="m.id" :data-state="cellClass(cellOf(p, m))"
                :title="cellTitle(cellOf(p, m), m)">
                <button v-if="cellOf(p, m)" type="button" @click="open(p, m)">
                  <template v-if="cellOf(p, m)!.state === 'done'">{{ cellOf(p, m)!.check === 'ok' ? '✓✓' : '✓' }} {{ mdAt(cellOf(p, m)!.done_at!) }}
                    <small v-if="cellOf(p, m)!.check === 'wait'">{{ t('trn.so.s.wait') }}</small></template>
                  <template v-else-if="cellOf(p, m)!.check === 'not_yet'">✗ <small>{{ t('trn.so.not_yet_state') }}</small></template>
                  <template v-else-if="cellOf(p, m)!.state === 'at'"><i class="trp-dot half"></i>{{ cellOf(p, m)!.seen }}/{{ m.steps }}</template>
                  <template v-else><i class="trp-dot"></i></template>
                  <small v-if="cellOf(p, m)!.again" class="trp-upd">{{ t('trn.up.state') }}</small>
                  <small v-if="cellOf(p, m)!.state !== 'done' && cellOf(p, m)!.due_on">{{ md(cellOf(p, m)!.due_on!) }}</small>
                </button>
                <span v-else>—</span>
              </td>
            </tr>
          </tbody>
        </table>
        <p class="small muted trp-legend">
          <span class="trp-cell done"><span>✓</span></span>{{ t('trn.pg.s.done') }}
          <span class="trp-cell checked"><span>✓✓</span></span>{{ t('trn.so.s.checked') }}
          <span class="trp-cell wait"><span>✓</span></span>{{ t('trn.so.s.wait') }}
          <span class="trp-cell at"><span><i class="trp-dot half"></i></span></span>{{ t('trn.pg.s.at', { a: 'n', b: 'm' }) }}
          <span class="trp-cell new"><span><i class="trp-dot"></i></span></span>{{ t('trn.pg.s.new') }}
          <span class="trp-cell late"><span>!</span></span>{{ t('trn.pg.s.overdue') }}
          <span class="trp-cell none"><span>—</span></span>{{ t('trn.pg.s.none') }}</p>
      </div>

      <div v-else class="ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('trn.col.manual') }}</th><th class="right">{{ t('trn.pg.must_n') }}</th><th class="right">{{ t('trn.pg.done_n') }}</th>
            <th class="right">{{ t('trn.pg.overdue_n') }}</th><th>{{ t('trn.pg.rate') }}</th><th class="right">{{ t('trn.pg.avg') }}</th>
            <th class="right">{{ t('trn.so.col') }}</th><th>{{ t('trn.q.missed') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="m in board.manuals" :key="m.id" data-testid="progress-manual" :data-col="m.id">
              <td><b class="ox-strong">{{ m.title }}</b></td>
              <td class="right">{{ m.must }}</td><td class="right">{{ m.done }}</td>
              <td class="right"><b v-if="m.overdue" class="trp-red">{{ m.overdue }}</b><template v-else>0</template></td>
              <td><span class="trn-meter trp-rate"><i :style="{ width: pct(m) + '%' }"></i></span><span class="small">{{ pct(m) }}%</span></td>
              <td class="right nowrap">{{ m.done ? mins(m.avg_seconds) : '—' }}</td>
              <td class="right nowrap">{{ m.signoff ? `${m.checked}/${m.done}` : '—' }}</td>
              <td class="trp-missed" data-testid="col-missed"><template v-if="m.missed">{{ m.missed.text }}<br /><span class="small muted">{{ t('trn.q.missed_n', { a: m.missed.misses, b: m.missed.tries }) }}</span></template>
                <span v-else class="muted">{{ m.quiz ? t('trn.q.missed_none') : '—' }}</span></td>
              <td class="right"><button v-if="!viewing && m.done < m.must" class="btn small" data-act="nudge" :disabled="!m.nudgable || busy === m.id" @click="nudge(m)">
                {{ m.nudgable ? t('trn.pg.nudge') : t('trn.pg.nudged') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="detail.open" class="sheet-mask" @click.self="detail.open = false">
      <div class="sheet center" data-testid="progress-detail">
        <div class="sheet-head"><h2>{{ detail.d?.name }} · {{ detail.col?.title }}</h2></div>
        <div v-if="detail.d" class="sheet-body stack">
          <p v-if="!detail.d.cell" class="muted">{{ t('trn.pg.not_must') }}</p>
          <template v-else>
            <p><span class="trp-cell" :class="cellClass(detail.d.cell)"><span>{{ detail.d.cell.state === 'done' ? '✓' : detail.d.cell.overdue ? '!' : '' }}</span></span>
              <b>{{ cellTitle(detail.d.cell, detail.col!) }}</b></p>
            <dl class="trp-dl">
              <dt>{{ t('trn.pg.since') }}</dt><dd>{{ day(detail.d.cell.since) }}</dd>
              <template v-if="detail.d.cell.due_on"><dt>{{ t('trn.pg.due_on') }}</dt><dd>{{ md(detail.d.cell.due_on) }}</dd></template>
              <template v-if="detail.d.started_at"><dt>{{ t('trn.pg.started') }}</dt><dd>{{ day(detail.d.started_at) }}</dd></template>
              <template v-if="detail.d.cell.done_at"><dt>{{ t('trn.pg.done_at') }}</dt><dd>{{ day(detail.d.cell.done_at) }}</dd></template>
              <template v-if="detail.d.cell.seconds"><dt>{{ t('trn.views.time') }}</dt><dd>{{ mins(detail.d.cell.seconds) }}</dd></template>
              <template v-if="detail.d.quiz_tries"><dt>{{ t('trn.q.title') }}</dt><dd data-testid="detail-quiz">{{ t('trn.q.best_tries', { n: detail.d.quiz_best ?? 0, m: detail.d.quiz_tries }) }}</dd></template>
              <template v-if="detail.d.signoff_by"><dt>{{ t('trn.so.col') }}</dt><dd data-testid="detail-check">
                {{ detail.d.cell.check === 'not_yet' ? t('trn.so.not_yet_state') : t('trn.so.s.checked') }} · {{ detail.d.signoff_by }} · {{ day(detail.d.signoff_at ?? null) }}
                <template v-if="detail.d.signoff_note"><br />“{{ detail.d.signoff_note }}”</template>
                <template v-if="detail.d.checks?.length"><br /><span class="small muted">{{ t('trn.so.ticked', { n: detail.d.checks.length }) }}</span></template></dd></template>
            </dl>
            <p v-for="(p, f) in detail.d.watched" :key="f" class="small">🎬 {{ t('trn.pg.watched', { p }) }}</p>
          </template>
          <h3 class="trp-h">{{ t('trn.pg.views') }}</h3>
          <p v-if="!detail.d.views.length" class="small muted">{{ t('trn.pg.no_views') }}</p>
          <table v-else class="data">
            <thead><tr><th>{{ t('trn.views.day') }}</th><th class="right">{{ t('trn.views.steps') }}</th><th class="right">{{ t('trn.views.time') }}</th></tr></thead>
            <tbody><tr v-for="v in detail.d.views" :key="v.day" data-testid="detail-view"><td>{{ v.day }}</td><td class="right">{{ v.steps }}</td><td class="right">{{ mins(v.seconds) }}</td></tr></tbody>
          </table>
        </div>
        <div v-else class="sheet-body"><span class="muted">…</span></div>
        <div class="sheet-foot"><button class="btn block" @click="detail.open = false">{{ t('trn.r.back') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style>
.trp { display: grid; gap: 12px; }
.trp .ox-tools { flex-wrap: wrap; gap: 10px; align-items: center; }
.trp-export { margin-inline-start: auto; }
.trp-grid th, .trp-grid td { text-align: center; vertical-align: middle; }
.trp-grid .trp-who { text-align: start; position: sticky; inset-inline-start: 0; background: #fff; z-index: 1; min-width: 120px; }
.trp-col { min-width: 108px; max-width: 160px; }
.trp-col > * { display: block; }
.trp-t { font-weight: 700; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trp-red { color: var(--bad); }
.trp-cell > button, .trp-cell > span { display: inline-grid; place-items: center; gap: 1px; min-width: 64px; min-height: 36px; padding: 3px 6px; border-radius: 8px;
  border: 1px solid transparent; background: transparent; font: inherit; font-size: 13px; cursor: pointer; font-variant-numeric: tabular-nums; }
.trp-cell > button small { font-size: 11px; color: #8a7565; }
.trp-cell.done > * { background: #e6f2e2; color: #2f7a2a; font-weight: 700; }
.trp-cell.at > * { background: #fdf6ea; color: #7a5a2e; }
.trp-cell.new > * { background: #fff; border-color: var(--line); }
.trp-cell.checked > * { background: #cfe9c8; color: #1f6a1a; font-weight: 700; }
.trp-cell.wait > * { background: #fbecc8; color: #8a5a00; font-weight: 700; }
.trp-cell.notyet > * { background: #fdf0ec; color: #b42318; }
.trp-cell .trp-upd { color: #a15c07; font-weight: 700; }
.trp-missed { max-width: 260px; overflow-wrap: anywhere; }
.trp-cell.late > * { background: #fbe3df; color: #b42318; border-color: #f1b8b0; }
.trp-cell.none > * { background: #f4f1ec; color: #b4a596; cursor: default; }
.trp-dot { display: inline-block; width: 12px; height: 12px; border-radius: 50%; border: 2px solid currentColor; vertical-align: -1px; margin-inline-end: 4px; opacity: .7; }
.trp-dot.half { background: linear-gradient(90deg, currentColor 50%, transparent 50%); }
.trp-cell.late .trp-dot { color: #b42318; }
.trp-legend { display: flex; flex-wrap: wrap; gap: 6px 10px; align-items: center; margin-top: 10px; }
.trp-legend .trp-cell > span { min-width: 28px; min-height: 22px; cursor: default; }
.trp-rate { display: inline-block; width: 80px; margin-inline-end: 6px; vertical-align: middle; }
.trp-dl { display: grid; grid-template-columns: auto 1fr; gap: 4px 14px; margin: 0; }
.trp-dl dt { color: var(--muted); } .trp-dl dd { margin: 0; }
.trp-h { font-size: 15px; margin: 8px 0 0; }
.trp .sheet-head h2, .sheet .trp-h { overflow-wrap: anywhere; }
</style>
