<script setup lang="ts">
// "Today" (docs/CHECKLIST_DESIGN.md §9.1): a row a checklist (or a person), a
// block a time coloured by its state, a red line for now; on the right what
// needs a look and the photos just taken.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob, get, post } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { useLive } from '../../live'
import { ckError, hhmm, stateClass, type CkBoard, type CkPerson, type CkRun } from '../../checklist'
import { addDays, hoursInto } from '../staff/time'
import './strings'

const props = defineProps<{ staff: CkPerson[] }>()
const emit = defineEmits<{ new: [] }>()
const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const day = ref('')
const by = ref<'list' | 'person'>('list')
const board = ref<CkBoard | null>(null)
const error = ref('')
const notice = ref('')
const picked = ref<number | null>(null)

let seq = 0
async function load() {
  const mine = ++seq
  const b = await get<CkBoard>(`${base}/checklists/today${day.value ? '?day=' + day.value : ''}`)
  if (mine !== seq) return
  board.value = b
  if (!day.value) day.value = b.day
}
const { refreshNow } = useLive(() => `${base}/events`, load)
watch(day, (v, old) => { if (old) void refreshNow() })
const timer = setInterval(() => { void refreshNow() }, 60000)
onBeforeUnmount(() => clearInterval(timer))

const tz = computed(() => board.value?.timezone ?? 'Asia/Manila')
const isToday = computed(() => !!board.value && day.value === board.value.day)

// the hours the axis spans: from 07:00 (or the first start) to midnight (or the last end)
const span = computed(() => {
  const b = board.value
  let from = 7, to = 24
  for (const r of b?.runs ?? []) {
    from = Math.min(from, Math.floor(hoursInto(r.starts_at, day.value, tz.value)))
    to = Math.max(to, Math.ceil(hoursInto(r.due_at, day.value, tz.value)))
  }
  return { from: Math.max(-12, from), to: Math.min(36, to) }
})
const hours = computed(() => { const out = []; for (let h = span.value.from; h < span.value.to; h++) out.push(h); return out })
const pct = (h: number) => `${((h - span.value.from) / (span.value.to - span.value.from)) * 100}%`
const nowAt = computed(() => board.value && isToday.value ? hoursInto(board.value.now, day.value, tz.value) : null)

function place(r: CkRun) {
  const s = hoursInto(r.starts_at, day.value, tz.value), e = hoursInto(r.due_at, day.value, tz.value)
  const w = Math.max(e - s, (span.value.to - span.value.from) / 28)
  return { insetInlineStart: pct(s), width: `${(w / (span.value.to - span.value.from)) * 100}%` }
}
interface Row { key: string; title: string; sub: string; runs: CkRun[] }
const rows = computed<Row[]>(() => {
  const b = board.value
  if (!b) return []
  if (by.value === 'list') return b.lists.map(l => ({ key: 'l' + l.id, title: `${l.icon} ${l.name}`.trim(), sub: '',
    runs: b.runs.filter(r => r.checklist_id === l.id) }))
  return b.people.map(p => ({ key: 'p' + p.id, title: p.name, sub: t('role.' + p.role) !== 'role.' + p.role && p.role !== 'staff' ? t('role.' + p.role) : '',
    runs: b.runs.filter(r => r.user_id === p.id || (r.user_id === null && r.assignees.includes(p.id)) || r.doers.includes(p.id)) }))
    .filter(r => r.runs.length)
})
const label = (r: CkRun) => r.state === 'late' ? t('dk.overdue_n', { n: r.late_min }) : r.state === 'upcoming' ? hhmm(r.starts_at, tz.value)
  : r.state === 'missed' ? t('dk.st.missed') : `${r.done}/${r.total}`
const name = (id: number | null) => board.value?.people.find(p => p.id === id)?.name ?? props.staff.find(p => p.id === id)?.name ?? ''
const sel = computed(() => board.value?.runs.find(r => r.id === picked.value) ?? null)
const who = (r: CkRun) => (r.user_id ? [r.user_id] : r.assignees).map(name).filter(Boolean).join('、')

const attention = computed(() => (board.value?.runs ?? []).filter(r => r.state === 'late' || r.state === 'missed')
  .sort((a, b) => (a.state === 'late' ? 0 : 1) - (b.state === 'late' ? 0 : 1) || a.due_at.localeCompare(b.due_at)))
const listsN = computed(() => new Set(board.value?.runs.map(r => r.checklist_id)).size)

async function remind(r: CkRun) {
  error.value = ''; notice.value = ''
  try { const x = await post<{ people: number }>(`${base}/checklist-runs/${r.id}/remind`); notice.value = t('dk.reminded', { n: x.people }) } catch (e) { error.value = ckError(e) }
}

// photos come through the server: kept as object addresses while the page is open
const urls = ref<Record<number, string>>({})
async function photo(id: number) {
  if (urls.value[id] !== undefined) return
  urls.value[id] = ''
  try { urls.value[id] = await blob(`${base}/checklist-photos/${id}`) } catch { /* purged or not allowed */ }
}
watch(() => board.value?.photos, ps => { for (const p of ps ?? []) void photo(p.id) })
watch(sel, r => { for (const m of r?.marks ?? []) for (const id of m.photos) void photo(id) })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) if (u) URL.revokeObjectURL(u) })
const big = ref<number | null>(null)
const bigPhoto = computed(() => board.value?.photos.find(p => p.id === big.value) ?? null)
</script>

<template>
  <div v-if="board" class="ckboard" data-testid="ck-board" :data-day="day">
    <div class="ox-stats">
      <div class="ox-stat"><span class="l">{{ t('dk.k.total') }}</span><span class="v" data-k="total">{{ board.counts.total + board.counts.upcoming }}</span>
        <span class="s">{{ t('dk.k.total_s', { lists: listsN, runs: board.runs.length }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.k.done') }}</span><span class="v" data-k="done">{{ board.counts.done }}</span>
        <span class="s">{{ t('dk.k.done_s', { ok: board.counts.on_time, late: board.counts.late }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.st.late') }}</span><span class="v" :class="{ red: board.counts.overdue }" data-k="overdue">{{ board.counts.overdue }}</span>
        <span class="s">{{ attention.filter(r => r.state === 'late').map(r => r.name).slice(0, 2).join('、') }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.st.missed') }}</span><span class="v" :class="{ red: board.counts.missed }" data-k="missed">{{ board.counts.missed }}</span>
        <span class="s">{{ attention.filter(r => r.state === 'missed').map(r => r.name).slice(0, 2).join('、') }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.k.photos') }}</span><span class="v" data-k="photos">{{ board.counts.photos }}</span>
        <span class="s">{{ t('dk.k.photos_s') }}</span></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="ck-board-notice">{{ notice }}</div>

    <div class="ckmain">
      <section class="ox-panel ckline">
        <div class="ox-tools">
          <div class="ox-views"><button :class="{ on: by === 'list' }" data-by="list" @click="by = 'list'">{{ t('dk.by.list') }}</button>
            <button :class="{ on: by === 'person' }" data-by="person" @click="by = 'person'">{{ t('dk.by.person') }}</button></div>
          <button class="btn small" :aria-label="t('dk.prev_day')" @click="day = addDays(day, -1)">‹</button>
          <input v-model="day" type="date" data-testid="ck-day" />
          <button class="btn small" :aria-label="t('dk.next_day')" @click="day = addDays(day, 1)">›</button>
          <span class="small muted">{{ board.open === board.close ? t('dk.all_day') : t('dk.hours', { open: board.open, close: board.close }) }}</span>
        </div>
        <div v-if="!board.any" class="ox-empty ckempty">
          <p>{{ t('dk.empty') }}</p><button class="btn primary" @click="emit('new')">＋ {{ t('dk.new') }}</button></div>
        <div v-else class="tl">
          <div class="tl-axis"><div class="tl-name"></div><div class="tl-track">
            <span v-for="h in hours" :key="h" class="tl-h" :style="{ insetInlineStart: pct(h) }">{{ String(((h % 24) + 24) % 24).padStart(2, '0') }}</span></div></div>
          <div v-for="row in rows" :key="row.key" class="tl-row" :data-row="row.title">
            <div class="tl-name"><b>{{ row.title }}</b><span v-if="row.sub" class="small muted">{{ row.sub }}</span></div>
            <div class="tl-track">
              <span v-for="h in hours" :key="h" class="tl-grid" :style="{ insetInlineStart: pct(h) }"></span>
              <button v-for="r in row.runs" :key="r.id" class="tl-blk" :class="[r.state, { on: picked === r.id }]" :style="place(r)"
                :data-run="r.id" :data-state="r.state" :title="`${r.name} ${hhmm(r.starts_at, tz)}–${hhmm(r.due_at, tz)} · ${t('dk.st.' + r.state)}`" @click="picked = r.id">
                {{ label(r) }}</button>
            </div>
          </div>
          <div v-if="!rows.length" class="ox-empty">{{ t('dk.none_today') }}</div>
          <div v-if="nowAt !== null && nowAt >= span.from && nowAt <= span.to" class="tl-now" :style="{ '--x': (nowAt - span.from) / (span.to - span.from) }">
            <i>{{ hhmm(board.now, tz) }}</i></div>
        </div>
        <div class="tl-key small muted">
          <span v-for="s in ['done', 'late_done', 'late', 'missed', 'todo', 'upcoming']" :key="s" class="tl-k" :class="s"><i></i>{{ t('dk.st.' + s) }}</span>
        </div>
      </section>

      <aside class="ox-stack">
        <section v-if="sel" class="ox-panel ckdetail" data-testid="ck-run">
          <div class="ox-panel-h"><h2>{{ sel.icon }} {{ sel.name }}</h2><span class="ox-pill" :class="stateClass(sel.state)">{{ sel.state === 'late' ? t('dk.overdue_n', { n: sel.late_min }) : t('dk.st.' + sel.state) }}</span>
            <span class="grow"></span><button class="btn link" :aria-label="t('close')" @click="picked = null">×</button></div>
          <p class="small muted">{{ t('dk.run_times', { start: hhmm(sel.starts_at, tz), due: hhmm(sel.due_at, tz), close: hhmm(sel.closes_at, tz) }) }} · {{ t('dk.split.' + sel.split) }}</p>
          <p class="small"><span class="muted">{{ t('dk.col.who') }}</span> {{ who(sel) || '—' }}</p>
          <div v-for="m in sel.marks" :key="m.id" class="ckm" :data-mark="m.name" :data-state="m.state">
            <span class="ckdot" :class="stateClass(m.state)"></span>
            <div class="grow"><div>{{ m.name }} <span v-if="m.at_time" class="small muted">{{ hhmm(m.at_time, tz) }}</span></div>
              <div v-if="m.text" class="small">“{{ m.text }}”</div>
              <div v-if="m.photos.length" class="ckthumbs"><img v-for="id in m.photos" :key="id" :src="urls[id] || undefined" alt="" /></div>
              <div v-if="m.purged" class="small muted">{{ t('dk.purged', { n: m.purged }) }}</div></div>
            <span class="small" :class="m.state === 'late' ? 'bad' : 'muted'">{{ m.done_at ? `${m.done_by_name} ${hhmm(m.done_at, tz)}` : t('dk.st.' + m.state) }}
              <template v-if="m.late_min && m.done_at"> · {{ t('dk.late_n', { n: m.late_min }) }}</template>
              <template v-if="m.distance_m !== null && m.distance_m > 300"> · {{ t('dk.away', { m: m.distance_m }) }}</template></span>
          </div>
          <button v-if="sel.status === 'open' && sel.state !== 'upcoming'" class="btn primary" data-testid="ck-remind" @click="remind(sel)">{{ t('dk.remind') }}</button>
        </section>

        <section class="ox-panel" data-testid="ck-attention">
          <div class="ox-panel-h"><h2>{{ t('dk.attention') }} <span v-if="attention.length" class="n">{{ attention.length }}</span></h2></div>
          <div v-for="r in attention" :key="r.id" class="ckatt" :data-run="r.id">
            <span class="ox-pill" :class="stateClass(r.state)">{{ t('dk.st.' + r.state) }}</span>
            <div class="grow"><b>{{ r.name }} {{ hhmm(r.starts_at, tz) }}</b>
              <div class="small muted">{{ who(r) }} · {{ t('dk.left_n', { n: r.total - r.done }) }}<template v-if="r.state === 'late'"> · {{ t('dk.overdue_n', { n: r.late_min }) }}</template></div></div>
            <button v-if="r.state === 'late'" class="btn small" @click="remind(r)">{{ t('dk.remind_short') }}</button>
            <button v-else class="btn small" @click="picked = r.id">{{ t('dk.look') }}</button>
          </div>
          <p v-if="!attention.length" class="small muted">{{ t('dk.attention_none') }}</p>
        </section>

        <section class="ox-panel" data-testid="ck-photos">
          <div class="ox-panel-h"><h2>{{ t('dk.photos') }} <span class="n">{{ board.photos.length }}</span></h2></div>
          <div class="ckwall">
            <button v-for="p in board.photos.slice(0, 12)" :key="p.id" class="ckph" :data-photo="p.id" @click="big = p.id">
              <img :src="urls[p.id] || undefined" alt="" /><span class="small">{{ p.by }} {{ hhmm(p.taken_at, tz) }} · {{ p.item }}</span></button>
          </div>
          <p v-if="!board.photos.length" class="small muted">{{ t('dk.photos_none') }}</p>
        </section>
      </aside>
    </div>

    <div v-if="bigPhoto" class="sheet-mask" @click.self="big = null">
      <div class="ckbig"><img :src="urls[bigPhoto.id] || undefined" alt="" />
        <div class="row between"><span>{{ bigPhoto.list }} · {{ bigPhoto.item }} · {{ bigPhoto.by }} {{ hhmm(bigPhoto.taken_at, tz) }}</span>
          <button class="btn" @click="picked = bigPhoto.run_id; big = null">{{ t('dk.look') }}</button></div></div>
    </div>
  </div>
  <div v-else class="ox-empty">{{ t('loading') }}</div>
</template>

<style scoped>
.ckboard { display: grid; gap: 14px; }
.ox-stats { grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); }
.ckmain { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 14px; align-items: start; }
@media (max-width: 1100px) { .ckmain { grid-template-columns: minmax(0, 1fr); } }
.ckline { overflow: hidden; }
.ox-tools input[type=date] { width: auto; }
.ckempty { display: grid; gap: 10px; justify-items: center; }
.tl { position: relative; overflow-x: auto; --name: 170px; }
.tl-axis, .tl-row { display: grid; grid-template-columns: var(--name) minmax(560px, 1fr); }
.tl-axis { border-bottom: 1px solid var(--line); background: var(--head-bg); border-radius: 8px 8px 0 0; }
.tl-axis .tl-track { height: 30px; }
.tl-row { border-bottom: 1px solid #f0e6d8; min-height: 58px; }
.tl-name { padding: 8px 10px; display: grid; align-content: center; gap: 2px; min-width: 0; }
.tl-name b { font-size: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tl-track { position: relative; }
.tl-h { position: absolute; top: 7px; transform: translateX(-50%); font-size: 12px; color: #6f5a4b; font-variant-numeric: tabular-nums; }
.tl-grid { position: absolute; top: 0; bottom: 0; width: 1px; background: #f3ebdf; }
.tl-blk { position: absolute; top: 9px; bottom: 9px; min-width: 34px; border-radius: 8px; border: 1.5px solid; font: inherit; font-size: 12.5px; font-weight: 700;
  padding: 0 6px; cursor: pointer; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; background: #fff; color: #6f5a4b; border-color: #d9cbb8; }
.tl-blk.done { background: #e6f2e2; border-color: #9cc994; color: #2f7a2a; }
.tl-blk.late_done { background: #fdf0d5; border-color: #e7c27a; color: #a15c07; }
.tl-blk.late { background: #fbe3df; border-color: #b42318; color: #b42318; }
.tl-blk.missed { background: #7a1f16; border-color: #7a1f16; color: #fff; }
.tl-blk.todo, .tl-blk.soon { background: #e4ecf8; border-color: #9db5dc; color: #2556a8; }
.tl-blk.skipped { background: #efe9e1; color: #7b6657; text-decoration: line-through; }
.tl-blk.on { box-shadow: 0 0 0 3px rgba(180, 35, 24, .25); }
.tl-now { position: absolute; top: 0; bottom: 0; inset-inline-start: calc(var(--name) + (100% - var(--name)) * var(--x)); width: 2px; background: #d92d20; pointer-events: none; }
.tl-now i { position: absolute; top: 4px; inset-inline-start: -22px; background: #d92d20; color: #fff; font-style: normal; font-size: 11px; font-weight: 700; padding: 1px 5px; border-radius: 6px; }
.tl-key { display: flex; flex-wrap: wrap; gap: 12px; padding-top: 10px; }
.tl-k i { display: inline-block; width: 12px; height: 10px; border-radius: 3px; border: 1.5px solid #d9cbb8; margin-inline-end: 4px; vertical-align: -1px; }
.tl-k.done i { background: #e6f2e2; border-color: #9cc994; } .tl-k.late_done i { background: #fdf0d5; border-color: #e7c27a; }
.tl-k.late i { background: #fbe3df; border-color: #b42318; } .tl-k.missed i { background: #7a1f16; border-color: #7a1f16; }
.tl-k.todo i { background: #e4ecf8; border-color: #9db5dc; }
.ckdetail .ox-panel-h h2 { font-size: 16px; }
.ckm { display: flex; gap: 10px; align-items: flex-start; padding: 8px 0; border-bottom: 1px solid #f0e6d8; }
.ckm .grow { flex: 1; min-width: 0; }
.ckdot { width: 12px; height: 12px; border-radius: 50%; margin-top: 4px; flex: none; background: #d9cbb8; }
.ckdot.ok { background: #2f7a2a; } .ckdot.warn { background: #e0a43a; } .ckdot.bad { background: #b42318; } .ckdot.dark { background: #7a1f16; }
.ckdot.info, .ckdot.brand { background: #9db5dc; }
.ckthumbs { display: flex; gap: 6px; margin-top: 6px; } .ckthumbs img { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; background: #f3ebdf; }
.bad { color: var(--bad); }
.ckatt { display: flex; gap: 8px; align-items: center; padding: 8px 0; border-bottom: 1px solid #f0e6d8; }
.ckatt .grow { flex: 1; min-width: 0; }
.ckwall { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.ckph { border: 0; padding: 0; background: none; text-align: start; cursor: pointer; display: grid; gap: 3px; }
.ckph img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 8px; background: #f3ebdf; }
.ckph span { color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ckbig { background: #fff; border-radius: 12px; padding: 12px; max-width: min(92vw, 760px); margin: 5vh auto; display: grid; gap: 10px; }
.ckbig img { width: 100%; max-height: 75vh; object-fit: contain; background: #222; border-radius: 8px; }
</style>
