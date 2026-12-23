<script setup lang="ts">
// "Today" (docs/CHECKLIST_DESIGN.md §9.1): a row a checklist (or a person), a
// block a time coloured by its state, a red line for now; on the right what
// needs a look and the photos just taken. A manager looks at a photo and
// passes it or sends it back (§9.2); a time, or the whole day, is not done
// (§6.3).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob, del, get, post } from '../../api'
import { t } from '../../i18n'
import { session } from '../../session'
import { useLive } from '../../live'
import { answerText, awayOf, ckAttention, ckError, hhmm, retryPhoto, markName, stateClass, type CkBoard, type CkMark, type CkPerson, type CkRun } from '../../checklist'
import { addDays, hoursInto } from '../staff/time'
import CkReview from './CkReview.vue'
import CkFlags from './CkFlags.vue'
import './strings'
import './strings2'

const props = defineProps<{ staff: CkPerson[]; manage: boolean }>()
const emit = defineEmits<{ new: [] }>()
const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const day = ref('')
const by = ref<'list' | 'person' | 'photos'>('list')
const board = ref<CkBoard | null>(null)
const error = ref('')
const notice = ref('')
const picked = ref<number | null>(null)

let seq = 0
// a read that fails says so, and a day that could not be read shows no other
// day's runs (review 5b80f72 F09b-13)
async function load() {
  const mine = ++seq
  try {
    const b = await get<CkBoard>(`${base}/checklists/today${day.value ? '?day=' + day.value : ''}`)
    if (mine !== seq) return
    board.value = b
    if (!day.value) day.value = b.day
    if (loadFailed) { error.value = ''; loadFailed = false }
  } catch (e) {
    if (mine !== seq) return
    if (board.value && day.value && board.value.day !== day.value) board.value = null
    error.value = ckError(e); loadFailed = true
  }
}
let loadFailed = false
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
  : r.state === 'missed' ? t('dk.st.missed') : r.state === 'skipped' ? t('dk.st.skipped') : `${r.done}/${r.total}${r.abnormal ? ' ⚠' : ''}`
const name = (id: number | null) => board.value?.people.find(p => p.id === id)?.name ?? props.staff.find(p => p.id === id)?.name ?? ''
const sel = computed(() => board.value?.runs.find(r => r.id === picked.value) ?? null)
const who = (r: CkRun) => (r.user_id ? [r.user_id] : r.assignees).map(name).filter(Boolean).join('、')

const attention = computed(() => ckAttention(board.value?.runs ?? []))
const lateRuns = computed(() => (board.value?.runs ?? []).filter(r => r.state === 'late'))
const missedRuns = computed(() => (board.value?.runs ?? []).filter(r => r.state === 'missed'))
const listsN = computed(() => new Set(board.value?.runs.map(r => r.checklist_id)).size)

// one item looked at: from the time's details, "what needs a look" or a photo
const looking = ref<{ run: CkRun; mark: CkMark } | null>(null)
function look(run: CkRun, mark: CkMark) { looking.value = { run, mark } }
function lookPhoto(runID: number, markID: number) {
  const r = board.value?.runs.find(x => x.id === runID)
  const m = r?.marks?.find(x => x.id === markID)
  if (r && m) look(r, m)
}
async function looked(note: string) {
  looking.value = null; notice.value = note; error.value = ''
  await refreshNow()
}

// not done: this time (with a reason), or the whole day (§6.3)
async function skipRun(r: CkRun) {
  const reason = prompt(t('dk.skip.run_ask', { name: r.name }))
  if (reason === null) return
  error.value = ''; notice.value = ''
  try { await post(`${base}/checklist-runs/${r.id}/skip`, { reason }); notice.value = t('dk.skip.run_done'); await refreshNow() } catch (e) { error.value = ckError(e) }
}
async function unskipRun(r: CkRun) {
  error.value = ''; notice.value = ''
  try { await del(`${base}/checklist-runs/${r.id}/skip`); await refreshNow() } catch (e) { error.value = ckError(e) }
}
async function dayOff() {
  const reason = prompt(t('dk.off.ask', { day: day.value }))
  if (reason === null) return
  error.value = ''; notice.value = ''
  try { await post(`${base}/checklists/day-off`, { day: day.value, reason }); notice.value = t('dk.off.done'); await refreshNow() } catch (e) { error.value = ckError(e) }
}
async function dayOn() {
  if (!confirm(t('dk.off.undo_ask'))) return
  error.value = ''; notice.value = ''
  try { await del(`${base}/checklists/day-off?day=${day.value}`); await refreshNow() } catch (e) { error.value = ckError(e) }
}
const markLine = (m: CkMark) => {
  if (m.status === 'skipped') return m.text ? t('dk.skip_why', { why: m.text }) : t('dk.st.skipped')
  return answerText(m)
}

async function remind(r: CkRun) {
  error.value = ''; notice.value = ''
  try { const x = await post<{ people: number }>(`${base}/checklist-runs/${r.id}/remind`); notice.value = t('dk.reminded', { n: x.people }) } catch (e) { error.value = ckError(e) }
}

// photos come through the server: kept as object addresses while the page is open
const urls = ref<Record<number, string>>({})
async function photo(id: number) {
  if (urls.value[id] !== undefined) return
  urls.value[id] = ''
  try { urls.value[id] = await blob(`${base}/checklist-photos/${id}`) } catch (e) {
    // no signal or the server's own trouble: tried again next time (review 5b80f72 F09b-14)
    if (retryPhoto(e)) delete urls.value[id]
  }
}
watch(() => board.value?.photos, ps => { for (const p of ps ?? []) void photo(p.id) })
watch(sel, r => { for (const m of r?.marks ?? []) for (const id of m.photos) void photo(id) })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) if (u) URL.revokeObjectURL(u) })
const big = ref<number | null>(null)
const reviewOf = (markID: number) => {
  for (const r of board.value?.runs ?? []) { const m = r.marks?.find(x => x.id === markID); if (m) return m.review }
  return ''
}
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
        <span class="s">{{ lateRuns.map(r => r.name).slice(0, 2).join('、') }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.st.missed') }}</span><span class="v" :class="{ red: board.counts.missed }" data-k="missed">{{ board.counts.missed }}</span>
        <span class="s">{{ missedRuns.map(r => r.name).slice(0, 2).join('、') }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.st.abnormal') }}</span><span class="v" :class="{ amber: board.counts.unseen }" data-k="abnormal">{{ board.counts.abnormal }}</span>
        <span class="s">{{ board.counts.unseen ? t('dk.k.unseen', { n: board.counts.unseen }) : t('dk.k.abnormal_s') }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('dk.k.to_look') }}</span><span class="v" data-k="to_look">{{ board.counts.to_look }}</span>
        <span class="s">{{ t('dk.k.photos_n', { n: board.counts.photos }) }}</span></div>
    </div>
    <div v-if="board.day_off" class="banner warn row between" data-testid="ck-day-off">
      <span>{{ t('dk.off.banner', { reason: board.day_off.reason || '—', by: board.day_off.by }) }}</span>
      <button v-if="manage" class="btn small" data-testid="ck-day-on" @click="dayOn">{{ t('dk.off.undo') }}</button></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="ck-board-notice">{{ notice }}</div>

    <div class="ckmain">
      <section class="ox-panel ckline">
        <div class="ox-tools">
          <div class="ox-views"><button :class="{ on: by === 'list' }" data-by="list" @click="by = 'list'">{{ t('dk.by.list') }}</button>
            <button :class="{ on: by === 'person' }" data-by="person" @click="by = 'person'">{{ t('dk.by.person') }}</button>
            <button :class="{ on: by === 'photos' }" data-by="photos" @click="by = 'photos'">{{ t('dk.by.photos') }}</button></div>
          <button class="btn small" :aria-label="t('dk.prev_day')" @click="day = addDays(day, -1)">‹</button>
          <input v-model="day" type="date" data-testid="ck-day" />
          <button class="btn small" :aria-label="t('dk.next_day')" @click="day = addDays(day, 1)">›</button>
          <span class="small muted">{{ board.open === board.close ? t('dk.all_day') : t('dk.hours', { open: board.open, close: board.close }) }}</span>
          <span class="grow"></span>
          <button v-if="manage && board.any && !board.day_off && day >= board.day" class="btn small" data-testid="ck-day-off-btn" @click="dayOff">{{ t(isToday ? 'dk.off.today' : 'dk.off.that_day') }}</button>
        </div>
        <div v-if="by === 'photos'" class="ckwallbig" data-testid="ck-wall">
          <button v-for="p in board.photos" :key="p.id" class="ckph" :data-photo="p.id" @click="lookPhoto(p.run_id, p.mark_id)">
            <img :src="urls[p.id] || undefined" alt="" />
            <span class="small"><b>{{ p.item }}</b> · {{ p.by }} {{ hhmm(p.taken_at, tz) }}</span>
            <i v-if="reviewOf(p.mark_id)" class="rv" :class="reviewOf(p.mark_id)">{{ reviewOf(p.mark_id) === 'ok' ? '✓' : '↺' }}</i></button>
          <p v-if="!board.photos.length" class="small muted">{{ t('dk.photos_none') }}</p>
        </div>
        <div v-if="by === 'photos'"></div>
        <div v-else-if="!board.any" class="ox-empty ckempty">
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
        <div v-if="by !== 'photos'" class="tl-key small muted">
          <span v-for="s in ['done', 'late_done', 'late', 'missed', 'todo', 'upcoming', 'skipped']" :key="s" class="tl-k" :class="s"><i></i>{{ t('dk.st.' + s) }}</span>
        </div>
      </section>

      <aside class="ox-stack">
        <section v-if="sel" class="ox-panel ckdetail" data-testid="ck-run">
          <div class="ox-panel-h"><h2>{{ sel.icon }} {{ sel.name }}</h2><span class="ox-pill" :class="stateClass(sel.state)">{{ sel.state === 'late' ? t('dk.overdue_n', { n: sel.late_min }) : t('dk.st.' + sel.state) }}</span>
            <span class="grow"></span><button class="btn link" :aria-label="t('close')" @click="picked = null">×</button></div>
          <p class="small muted">{{ t('dk.run_times', { start: hhmm(sel.starts_at, tz), due: hhmm(sel.due_at, tz), close: hhmm(sel.closes_at, tz) }) }} · {{ t('dk.split.' + sel.split) }}</p>
          <p class="small"><span class="muted">{{ t('dk.col.who') }}</span> {{ who(sel) || '—' }}</p>
          <p v-if="sel.skip_kind" class="small muted">{{ t(sel.skip_kind === 'day' ? 'dk.skip.day_was' : 'dk.skip.run_was', { why: sel.skip_reason || '—' }) }}</p>
          <div v-for="m in sel.marks" :key="m.id" class="ckm" :class="{ abn: m.abnormal }" :data-mark="m.name" :data-state="m.state">
            <span class="ckdot" :class="stateClass(m.state)"></span>
            <div class="grow"><div>{{ markName(m) }} <span v-if="m.at_time" class="small muted">{{ hhmm(m.at_time, tz) }}</span></div>
              <div v-if="markLine(m)" class="small" :class="{ abnt: m.abnormal }">{{ markLine(m) }}</div>
              <CkFlags :flags="m.flags" :offline="m.offline" />
              <div v-if="m.photos.length" class="ckthumbs"><img v-for="id in m.photos" :key="id" :src="urls[id] || undefined" alt="" @click="look(sel, m)" /></div>
              <div v-if="m.purged" class="small muted">{{ t('dk.purged', { n: m.purged }) }}</div>
              <div v-if="m.review === 'redo'" class="small bad">{{ t('dk.sent_back', { who: m.review_by, why: m.review_note }) }}</div>
              <div v-else-if="m.review === 'ok'" class="small okc">✓ {{ t('dk.looked_ok', { who: m.review_by }) }}</div>
              <div v-else-if="m.status === 'missed' && m.review_note" class="small muted">{{ m.review_by }}：{{ m.review_note }}</div></div>
            <span class="small" :class="m.state === 'late' ? 'bad' : 'muted'">{{ m.done_at ? `${m.done_by_name} ${hhmm(m.done_at, tz)}` : t('dk.st.' + m.state) }}
              <template v-if="m.late_min && m.done_at"> · {{ t('dk.late_n', { n: m.late_min }) }}</template>
              <template v-if="m.via === 'desk'"> · {{ t('dk.rv.desk') }}</template>
              <template v-else-if="awayOf(m) !== null"> · {{ t('dk.away', { m: awayOf(m)! }) }}</template>
              <button v-if="(m.status === 'done' && m.review !== 'redo') || (manage && m.status === 'missed')" class="btn small lookb" data-act="look" @click="look(sel, m)">{{ m.status === 'missed' ? t('dk.rv.note_btn') : t('dk.look') }}</button></span>
          </div>
          <div class="row acts">
            <button v-if="sel.status === 'open' && sel.state !== 'upcoming'" class="btn primary" data-testid="ck-remind" @click="remind(sel)">{{ t('dk.remind') }}</button>
            <button v-if="manage && sel.status === 'open' && sel.done < sel.total" class="btn" data-testid="ck-skip-run" @click="skipRun(sel)">{{ t('dk.skip.run') }}</button>
            <button v-if="manage && sel.skip_kind === 'run'" class="btn" data-testid="ck-unskip-run" @click="unskipRun(sel)">{{ t('dk.skip.undo') }}</button>
          </div>
        </section>

        <section class="ox-panel" data-testid="ck-attention">
          <div class="ox-panel-h"><h2>{{ t('dk.attention') }} <span v-if="attention.length" class="n">{{ attention.length }}</span></h2></div>
          <div v-for="a in attention" :key="a.key" class="ckatt" :class="a.kind" :data-run="a.run.id" :data-kind="a.kind" :data-mark="a.mark?.name">
            <span class="ox-pill" :class="a.kind === 'abnormal' ? 'abn' : stateClass(a.kind)">{{ t('dk.st.' + a.kind) }}</span>
            <div v-if="a.mark" class="grow"><b>{{ a.run.icon }} {{ markName(a.mark) }}</b>
              <div class="small muted">{{ a.kind === 'abnormal' ? [a.mark.done_by_name, answerText(a.mark)].filter(Boolean).join(' · ')
                : `${a.run.name} · ${t('dk.due_at', { at: hhmm(a.mark.due_at, tz) })}` }}</div></div>
            <div v-else class="grow"><b>{{ a.run.icon }} {{ a.run.name }} {{ hhmm(a.run.starts_at, tz) }}</b>
              <div class="small muted">{{ who(a.run) }} · {{ t('dk.left_n', { n: a.run.total - a.run.done }) }} · {{ t('dk.overdue_n', { n: a.run.late_min }) }}</div></div>
            <button v-if="a.kind === 'late'" class="btn small" @click="remind(a.run)">{{ t('dk.remind_short') }}</button>
            <button v-else-if="a.mark && (a.kind === 'abnormal' || manage)" class="btn small" data-act="look" @click="look(a.run, a.mark)">{{ a.kind === 'missed' ? t('dk.rv.note_btn') : t('dk.look') }}</button>
          </div>
          <p v-if="!attention.length" class="small muted">{{ t('dk.attention_none') }}</p>
        </section>

        <section class="ox-panel" data-testid="ck-photos">
          <div class="ox-panel-h"><h2>{{ t('dk.photos') }} <span class="n">{{ board.photos.length }}</span></h2>
            <span class="grow"></span><button v-if="board.photos.length" class="btn link small" @click="by = 'photos'">{{ t('dk.photos_all') }}</button></div>
          <div class="ckwall">
            <button v-for="p in board.photos.slice(0, 12)" :key="p.id" class="ckph" :data-photo="p.id" @click="big = p.id">
              <img :src="urls[p.id] || undefined" alt="" /><span class="small">{{ p.by }} {{ hhmm(p.taken_at, tz) }} · {{ p.item }}</span>
              <i v-if="reviewOf(p.mark_id)" class="rv" :class="reviewOf(p.mark_id)">{{ reviewOf(p.mark_id) === 'ok' ? '✓' : '↺' }}</i></button>
          </div>
          <p v-if="!board.photos.length" class="small muted">{{ t('dk.photos_none') }}</p>
        </section>
      </aside>
    </div>

    <div v-if="bigPhoto" class="sheet-mask" @click.self="big = null">
      <div class="ckbig"><img :src="urls[bigPhoto.id] || undefined" alt="" />
        <div class="row between"><span>{{ bigPhoto.list }} · {{ bigPhoto.item }} · {{ bigPhoto.by }} {{ hhmm(bigPhoto.taken_at, tz) }}</span>
          <span class="row gap"><button class="btn" @click="picked = bigPhoto.run_id; big = null">{{ t('dk.rv.open_run') }}</button>
            <button class="btn primary" data-testid="ck-big-look" @click="lookPhoto(bigPhoto.run_id, bigPhoto.mark_id); big = null">{{ t('dk.rv.look') }}</button></span></div></div>
    </div>
    <CkReview v-if="looking" :key="looking.mark.id" :mark="looking.mark" :run="looking.run" :tz="tz" :branch="bid" :manage="manage"
      @close="looking = null" @changed="looked" />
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
.tl-k.skipped i { background: #efe9e1; }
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
.ckwallbig { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.ckph { position: relative; }
.ckph .rv { position: absolute; top: 6px; inset-inline-end: 6px; width: 22px; height: 22px; border-radius: 50%; display: grid; place-items: center; font-style: normal;
  font-size: 12px; font-weight: 800; color: #fff; background: #2f7a2a; }
.ckph .rv.redo { background: #b42318; }
.ckm.abn { background: #fff8e6; } .abnt { color: #a15c07; font-weight: 700; } .okc { color: #2f7a2a; }
.ckatt.abnormal b { color: #a15c07; }
.lookb { margin-inline-start: 6px; }
.ckthumbs img { cursor: zoom-in; }
.acts { gap: 8px; flex-wrap: wrap; margin-top: 8px; }
.ox-stat .v.amber { color: #a15c07; }
.ox-pill.abn { background: #fdf0d5; color: #a15c07; }
.ckbig img { width: 100%; max-height: 75vh; object-fit: contain; background: #222; border-radius: 8px; }
</style>
