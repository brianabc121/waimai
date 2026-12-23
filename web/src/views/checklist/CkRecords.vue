<script setup lang="ts">
// "记录" (docs/CHECKLIST_DESIGN.md §9.3, mockup 10): every time of a range of
// days, filtered by checklist, person and state; one opened on the right
// with each item, its photos and what looks wrong; the photo wall to look
// through many photos at once; the export, an item a row.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { blob, get } from '../../api'
import { locale, t } from '../../i18n'
import { session } from '../../session'
import { answerText, awayOf, ckError, hhmm, markName, retryPhoto, stateClass, type CkMark, type CkRecord, type CkRecords, type CkRun, type CkWallPhoto } from '../../checklist'
import { addDays } from '../staff/time'
import CkFlags from './CkFlags.vue'
import CkReview from './CkReview.vue'
import './strings'
import './strings2'
import './strings3'

const props = defineProps<{ manage: boolean }>()
const bid = session.branchId!
const base = `/merchant/branches/${bid}`
const route = useRoute()

const from = ref(''), to = ref('')
const list = ref(0), user = ref(0)
const state = ref('')
const mode = ref<'list' | 'wall'>('list')
const data = ref<CkRecords | null>(null)
const error = ref('')
const busy = ref(false)
const STATES = ['', 'late', 'missed', 'abnormal', 'redo', 'flagged', 'skipped', 'offline']

const q = () => {
  const p = new URLSearchParams()
  if (from.value) p.set('from', from.value)
  if (to.value) p.set('to', to.value)
  if (list.value) p.set('list', String(list.value))
  if (user.value) p.set('user', String(user.value))
  if (state.value) p.set('state', state.value)
  return p
}
let seq = 0
async function load() {
  const mine = ++seq
  busy.value = true; error.value = ''
  try {
    const d = await get<CkRecords>(`${base}/checklists/records?${q()}`)
    if (mine !== seq) return
    data.value = d
    if (!from.value) { from.value = d.from; to.value = d.to }
  } catch (e) { error.value = ckError(e) }
  busy.value = false
  if (mode.value === 'wall') void loadWall(true)
}
onMounted(async () => {
  await load()
  // a link from the export opens its time
  const run = Number(route.query.run)
  if (run) void openRun(run)
})
watch([from, to, list, user, state], (v, old) => { if (old[0] !== '' || v[0] === '') void load() })
const tz = computed(() => data.value?.timezone ?? 'Asia/Manila')
const quick = (days: number) => { if (data.value) { to.value = data.value.to; from.value = addDays(to.value, -(days - 1)) } }
const nameOf = (id: number) => data.value?.people.find(p => p.id === id)?.name ?? ''
const who = (r: CkRun) => (r.user_id ? [r.user_id] : r.doers.length ? r.doers : r.assignees).map(nameOf).filter(Boolean).join('、')

// one time, on the right
const sel = ref<CkRun | null>(null)
async function openRun(id: number) {
  try { sel.value = await get<CkRun>(`${base}/checklist-runs/${id}`); for (const m of sel.value.marks ?? []) for (const p of m.photos) void loadPhoto(p) } catch (e) { error.value = ckError(e) }
}
const urls = ref<Record<number, string>>({})
async function loadPhoto(id: number) {
  if (urls.value[id] !== undefined) return
  urls.value[id] = ''
  try { urls.value[id] = await blob(`${base}/checklist-photos/${id}`) } catch (e) { if (retryPhoto(e)) delete urls.value[id] /* else: kept its time */ }
}
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) if (u) URL.revokeObjectURL(u) })
const big = ref<string | null>(null)
const markLine = (m: CkMark) => answerText(m)

// a manager looks at a photo, passes it or sends it back
const looking = ref<{ run: CkRun; mark: CkMark } | null>(null)
async function looked() {
  looking.value = null
  if (sel.value) await openRun(sel.value.id)
  void load()
}

// the photo wall: 30 a page
const wall = ref<CkWallPhoto[]>([])
const wallPage = ref(1)
const wallMore = ref(false)
// each read numbered: a slow answer for an earlier filter is left (review
// 5b80f72 F09b-12)
let wallSeq = 0
const wallBusy = ref(false)
async function loadWall(fresh = false) {
  if (fresh) { wallPage.value = 1; wall.value = [] }
  const n = ++wallSeq
  wallBusy.value = true
  try {
    const p = q(); p.set('page', String(wallPage.value))
    const w = await get<{ photos: CkWallPhoto[]; more: boolean }>(`${base}/checklists/wall?${p}`)
    if (n !== wallSeq) return
    wall.value = fresh ? w.photos : [...wall.value, ...w.photos]
    wallMore.value = w.more
    for (const x of w.photos) void loadPhoto(x.id)
  } catch (e) {
    if (n !== wallSeq) return
    error.value = ckError(e)
    // the page that did not come is asked for again by the next press, not the one after it
    if (!fresh) wallPage.value--
  }
  if (n === wallSeq) wallBusy.value = false
}
// One page at a time. Pressed twice quickly, 更多 asked for pages 2 and 3 at
// once, and page 2's answer was dropped as late (it is the numbering above
// that tells a late answer): the wall showed pages 1 and 3 (review 21f1e0c
// F08+F09a+F09b-7).
const moreWall = () => { if (wallBusy.value) return; wallPage.value++; void loadWall() }
watch(mode, m => { if (m === 'wall') void loadWall(true) })

// the export: an item a row, in the reader's language
const exporting = ref(false)
async function exportXLSX() {
  exporting.value = true
  try {
    const p = q(); p.set('format', 'xlsx'); p.set('lang', locale.value)
    const url = await blob(`${base}/checklists/records?${p}`)
    const a = document.createElement('a')
    a.href = url; a.download = `checklists-${from.value}-${to.value}.xlsx`; a.click()
    setTimeout(() => URL.revokeObjectURL(url), 5000)
  } catch (e) { error.value = ckError(e) }
  exporting.value = false
}
const tags = (r: CkRecord) => [
  r.abnormal ? { k: 'abn', text: t('dk.rec.abn_n', { n: r.abnormal }) } : null,
  r.redo ? { k: 'bad', text: t('dk.rec.redo_n', { n: r.redo }) } : null,
  r.flagged ? { k: 'warn', text: t('dk.rec.flag_n', { n: r.flagged }) } : null,
  r.offline ? { k: 'plain', text: t('dk.rec.offline_n', { n: r.offline }) } : null,
  r.skipped && r.status !== 'skipped' ? { k: 'plain', text: t('dk.rec.skip_n', { n: r.skipped }) } : null,
].filter(Boolean) as { k: string; text: string }[]
const runPill = (r: CkRun) => r.state === 'late' ? t('dk.overdue_n', { n: r.late_min }) : t('dk.st.' + r.state)
</script>

<template>
  <section class="ckrec" data-testid="ck-records">
    <div class="ox-panel ckfilters">
      <div class="row gap wrap">
        <label class="stack1 small"><span>{{ t('dk.rec.from') }}</span><input v-model="from" type="date" data-testid="ck-rec-from" /></label>
        <label class="stack1 small"><span>{{ t('dk.rec.to') }}</span><input v-model="to" type="date" data-testid="ck-rec-to" /></label>
        <div class="ox-chips quick"><button @click="quick(1)">{{ t('dk.rec.day1') }}</button><button @click="quick(7)">{{ t('dk.rec.day7') }}</button>
          <button @click="quick(30)">{{ t('dk.rec.day30') }}</button></div>
        <label class="stack1 small"><span>{{ t('dk.col.name') }}</span>
          <select v-model.number="list" data-testid="ck-rec-list"><option :value="0">{{ t('dk.rec.all_lists') }}</option>
            <option v-for="l in data?.lists ?? []" :key="l.id" :value="l.id">{{ l.icon }} {{ l.name }}</option></select></label>
        <label class="stack1 small"><span>{{ t('dk.rec.person') }}</span>
          <select v-model.number="user" data-testid="ck-rec-user"><option :value="0">{{ t('dk.rec.everyone') }}</option>
            <option v-for="p in data?.people ?? []" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
        <span class="grow"></span>
        <div class="ox-chips"><button :class="{ on: mode === 'list' }" data-mode="list" @click="mode = 'list'">{{ t('dk.rec.mode_list') }}</button>
          <button :class="{ on: mode === 'wall' }" data-mode="wall" @click="mode = 'wall'">{{ t('dk.rec.mode_wall') }}</button></div>
        <button class="btn" :disabled="exporting" data-testid="ck-rec-export" @click="exportXLSX">{{ t('dk.rec.export') }}</button>
      </div>
      <div class="ox-chips states">
        <button v-for="s in STATES" :key="s" :class="{ on: state === s }" :data-state="s || 'all'" @click="state = s">{{ t('dk.rec.st.' + (s || 'all')) }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div class="ckrecbody" :class="{ two: !!sel && mode === 'list' }">
      <div v-if="mode === 'list'" class="ox-panel flush">
        <div class="ox-scroll">
          <table class="data">
            <thead><tr><th>{{ t('dk.rec.date') }}</th><th>{{ t('dk.rec.time') }}</th><th>{{ t('dk.col.name') }}</th><th>{{ t('dk.col.who') }}</th>
              <th>{{ t('dk.rec.done') }}</th><th class="num">{{ t('dk.rec.photos') }}</th><th>{{ t('dk.rec.marks') }}</th></tr></thead>
            <tbody>
              <tr v-for="r in data?.records ?? []" :key="r.id" class="rrow" :class="{ on: sel?.id === r.id }" :data-run="r.id" :data-list="r.name" @click="openRun(r.id)">
                <td class="nowrap">{{ r.day.slice(5) }}</td>
                <td class="nowrap">{{ hhmm(r.starts_at, tz) }}–{{ hhmm(r.due_at, tz) }}</td>
                <td><b>{{ r.icon }} {{ r.name }}</b></td>
                <td class="small">{{ who(r) || '—' }}</td>
                <td class="nowrap"><span class="ox-pill" :class="stateClass(r.state)">{{ runPill(r) }}</span> <span class="small muted">{{ r.done }}/{{ r.total }}</span>
                  <span v-if="r.state === 'late_done'" class="small muted"> · {{ t('dk.late_n', { n: r.late_min }) }}</span></td>
                <td class="num">{{ r.photos || '' }}</td>
                <td><span class="rtags"><span v-for="x in tags(r)" :key="x.text" class="rtag" :class="x.k">{{ x.text }}</span></span></td>
              </tr>
              <tr v-if="data && !data.records.length"><td colspan="7" class="ox-empty">{{ busy ? '…' : t('dk.rec.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <p v-if="data?.more" class="small muted ckfoot">{{ t('dk.rec.more') }}</p>
      </div>

      <div v-else class="ox-panel" data-testid="ck-wall">
        <p class="small muted">{{ t('dk.rec.wall_hint') }}</p>
        <div class="wallgrid">
          <button v-for="p in wall" :key="p.id" class="wph" :data-photo="p.id" @click="openRun(p.run_id); mode = 'list'">
            <img :src="urls[p.id] || undefined" alt="" />
            <span class="cap"><b>{{ p.item }}</b><br />{{ p.day.slice(5) }} {{ hhmm(p.taken_at, tz) }} · {{ p.by }}</span>
            <CkFlags :flags="p.flags" />
            <span v-if="p.review === 'redo'" class="rtag bad">{{ t('dk.st.returned') }}</span>
          </button>
        </div>
        <p v-if="!wall.length" class="ox-empty">{{ t('dk.rec.no_photos') }}</p>
        <button v-if="wallMore" class="btn block" :disabled="wallBusy" data-testid="ck-wall-more" @click="moreWall">{{ t('dk.rec.more_photos') }}</button>
      </div>

      <section v-if="sel && mode === 'list'" class="ox-panel ckdetail" data-testid="ck-rec-run">
        <div class="ox-panel-h"><h2>{{ sel.icon }} {{ sel.name }}</h2><span class="ox-pill" :class="stateClass(sel.state)">{{ runPill(sel) }}</span>
          <span class="grow"></span><button class="btn link" :aria-label="t('close')" @click="sel = null">×</button></div>
        <p class="small muted">{{ sel.day }} · {{ t('dk.run_times', { start: hhmm(sel.starts_at, tz), due: hhmm(sel.due_at, tz), close: hhmm(sel.closes_at, tz) }) }}</p>
        <p v-if="sel.skip_kind" class="small muted">{{ t(sel.skip_kind === 'day' ? 'dk.skip.day_was' : 'dk.skip.run_was', { why: sel.skip_reason || '—' }) }}</p>
        <div v-for="m in sel.marks" :key="m.id" class="ckm" :data-mark="m.name" :data-state="m.state">
          <span class="ckdot" :class="stateClass(m.state)"></span>
          <div class="grow">
            <div>{{ markName(m) }} <span class="small muted">{{ t('dk.m.' + m.method) }}</span></div>
            <div v-if="markLine(m)" class="small" :class="{ abnt: m.abnormal }">{{ markLine(m) }}</div>
            <div class="small muted">{{ m.done_at ? `${m.done_by_name} ${hhmm(m.done_at, tz)}` : t('dk.st.' + m.state) }}
              <template v-if="m.late_min && m.done_at"> · {{ t('dk.late_n', { n: m.late_min }) }}</template>
              <template v-if="m.via === 'desk'"> · {{ t('dk.rv.desk') }}</template>
              <template v-else-if="awayOf(m) !== null"> · {{ t('dk.away', { m: awayOf(m)! }) }}</template></div>
            <CkFlags :flags="m.flags" :offline="m.offline" />
            <div v-if="m.photos.length" class="ckthumbs"><img v-for="id in m.photos" :key="id" :src="urls[id] || undefined" alt="" @click="big = urls[id] || null" /></div>
            <div v-if="m.purged" class="small muted">{{ t('dk.purged', { n: m.purged }) }}</div>
            <div v-if="m.review === 'redo'" class="small bad">{{ t('dk.sent_back', { who: m.review_by, why: m.review_note }) }}</div>
            <div v-else-if="m.review === 'ok'" class="small okc">✓ {{ t('dk.looked_ok', { who: m.review_by }) }}</div>
            <div v-else-if="m.review_note" class="small muted">{{ m.review_by }}：{{ m.review_note }}</div>
          </div>
          <button v-if="props.manage && ((m.status === 'done' && m.review !== 'redo' && sel.status !== 'skipped') || m.status === 'missed')" class="btn small" data-act="look"
            @click="looking = { run: sel!, mark: m }">{{ m.status === 'missed' ? t('dk.rv.note_btn') : t('dk.look') }}</button>
        </div>
      </section>
    </div>

    <div v-if="big" class="bigph" @click="big = null"><img :src="big" alt="" /></div>
    <CkReview v-if="looking" :run="looking.run" :mark="looking.mark" :tz="tz" :branch="bid" :manage="props.manage" @close="looking = null" @changed="looked" />
  </section>
</template>

<style scoped>
.ckrec { display: grid; gap: 12px; }
.ckfilters { display: grid; gap: 10px; }
.ckfilters input[type=date], .ckfilters select { min-width: 130px; }
.quick { align-self: flex-end; }
.states { flex-wrap: wrap; }
.ckrecbody { display: grid; gap: 12px; align-items: start; }
.ckrecbody.two { grid-template-columns: minmax(0, 1.4fr) minmax(300px, 1fr); }
@media (max-width: 980px) { .ckrecbody.two { grid-template-columns: 1fr; } }
.rrow { cursor: pointer; }
.rrow.on td { background: #fff6ec; }
.nowrap { white-space: nowrap; }
.rtags { display: inline-flex; gap: 4px; flex-wrap: wrap; }
.rtag { font-size: 11.5px; font-weight: 700; padding: 1px 7px; border-radius: 999px; background: #efe9e1; color: #6f5a4b; white-space: nowrap; }
.rtag.abn { background: #fdf0d5; color: #a15c07; } .rtag.bad { background: #fbe3df; color: #b42318; } .rtag.warn { background: #fdf0d5; color: #a15c07; }
.ckfoot { padding: 10px 14px; margin: 0; }
.ckdetail { display: grid; gap: 8px; align-content: start; }
.ckm { display: flex; gap: 10px; align-items: flex-start; padding: 8px 0; border-top: 1px solid #f0e6d8; }
.ckdot { width: 9px; height: 9px; border-radius: 50%; margin-top: 6px; background: #c9b8a6; flex: none; }
.ckdot.ok { background: #2f7a2a; } .ckdot.warn, .ckdot.abn { background: #d98a0b; } .ckdot.bad { background: #b42318; } .ckdot.dark { background: #4a3b30; } .ckdot.info { background: #2556a8; }
.abnt { color: #a15c07; font-weight: 600; }
.okc { color: #2f7a2a; } .bad { color: #b42318; }
.ckthumbs { display: flex; gap: 6px; margin-top: 4px; flex-wrap: wrap; }
.ckthumbs img { width: 64px; height: 64px; object-fit: cover; border-radius: 6px; background: #f3ece3; cursor: zoom-in; }
.wallgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.wph { display: grid; gap: 4px; text-align: start; border: 1px solid var(--line); border-radius: 10px; padding: 6px; background: #fff; cursor: pointer; font: inherit; }
.wph img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 6px; background: #f3ece3; }
.wph .cap { font-size: 12px; color: #6f5a4b; line-height: 1.35; }
.bigph { position: fixed; inset: 0; background: rgba(0, 0, 0, .75); display: grid; place-items: center; z-index: 60; cursor: zoom-out; }
.bigph img { max-width: 92vw; max-height: 92vh; border-radius: 8px; }
</style>
