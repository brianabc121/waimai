<script setup lang="ts">
// The workbench's "清单" (docs/CHECKLIST_DESIGN.md §7, mockup 05, 06): the
// person's day in time order, one checklist with its items, and doing an
// item: a tick, a line, or photos taken now with the store, the name and the
// time burnt in.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { blob, del, get, post } from '../../api'
import { sendFile } from '../../directUpload'
import { locale, t } from '../../i18n'
import { session } from '../../session'
import { useLive } from '../../live'
import { ckError, hhmm, stateClass, type CkMark, type CkRun, type WorkDay } from '../../checklist'
import { here } from './duty'
import { watermark } from './proofPhoto'
import { dayOf, weekday } from '../staff/time'
import './strings'
import '../checklist/strings'

const props = defineProps<{ active: boolean; openRun?: number | null }>()
const emit = defineEmits<{ count: [n: number, late: number, next: string | null]; any: [yes: boolean] }>()
const bid = session.branchId!
const day = ref<WorkDay | null>(null)
const run = ref<CkRun | null>(null)
const sheet = ref<CkMark | null>(null)
const error = ref('')
const busy = ref(false)
const text = ref('')
const tz = computed(() => day.value?.timezone ?? 'Asia/Manila')

async function load() {
  const d = await get<WorkDay>(`/work/checklists?branch=${bid}&lang=${locale.value}`)
  day.value = d
  emit('count', d.left, d.late, d.next_due); emit('any', d.any || d.runs.length > 0)
  if (run.value) {
    const fresh = d.runs.find(r => r.id === run.value!.id)
    if (fresh) await openRun(fresh.id, true)
  }
}
const { refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, load)
const timer = setInterval(() => { void refreshNow() }, 60000)
onBeforeUnmount(() => clearInterval(timer))
watch(locale, () => { void refreshNow() })
watch(() => props.active, on => { if (on) void refreshNow() })

async function openRun(id: number, quiet = false) {
  if (!id) return
  try {
    const r = await get<CkRun>(`/work/checklist-runs/${id}?lang=${locale.value}`)
    run.value = r
    if (sheet.value) sheet.value = r.marks?.find(m => m.id === sheet.value!.id) ?? null
    if (!quiet) error.value = ''
  } catch (e) { if (!quiet) error.value = ckError(e) }
}
// a reminder opens the time it is about
watch(() => props.openRun, id => { if (id) void openRun(id) }, { immediate: true })

const progress = computed(() => {
  const runs = (day.value?.runs ?? []).filter(r => r.id)
  const done = runs.reduce((n, r) => n + r.done, 0), total = runs.reduce((n, r) => n + r.total, 0)
  let late = 0
  for (const r of runs) if (r.state === 'late_done') late++
  return { done, total, late, onTime: runs.filter(r => r.state === 'done').length }
})
const nowAt = computed(() => day.value?.now ?? '')
const dayTitle = computed(() => day.value ? `${day.value.day.slice(5)} ${t('dk.wd.' + weekday(day.value.day))}` : '')
const firstOpen = computed(() => day.value?.runs.find(r => r.id && ['late', 'soon', 'todo'].includes(r.state)) ?? null)
const nowIndex = computed(() => (day.value?.runs ?? []).findIndex(r => r.starts_at > nowAt.value))

const runSub = (r: CkRun) => {
  if (!r.id) return t('dk.w.after_clock_on')
  if (r.state === 'upcoming') return `${t('dk.items_n', { n: r.total })} · ${t('dk.starts_at', { at: hhmm(r.starts_at, tz.value) })} · ${t('dk.due_at', { at: hhmm(r.due_at, tz.value) })}`
  if (r.state === 'done' || r.state === 'late_done') return t('dk.w.done_at', { at: hhmm(r.done_at, tz.value) })
  if (r.state === 'missed') return t('dk.w.missed', { n: r.total - r.done })
  return `${t('dk.due_at', { at: hhmm(r.due_at, tz.value) })} · ${t('dk.w.left_n', { n: r.total - r.done })}`
}
const pill = (r: CkRun) => r.state === 'late' ? t('dk.overdue_n', { n: r.late_min }) : r.state === 'upcoming' ? t('dk.st.upcoming')
  : r.state === 'done' ? `✓ ${r.done}/${r.total}` : `${r.done}/${r.total}`

// ---- one time ----
const marks = computed(() => [...(run.value?.marks ?? [])].sort((a, b) => (a.at_time ?? '~').localeCompare(b.at_time ?? '~')))
const doable = (m: CkMark) => !!run.value && run.value.state !== 'upcoming' && ['todo', 'soon', 'late'].includes(m.state)
const markSub = (m: CkMark) => {
  if (m.done_at) return `${m.done_by_name} ${hhmm(m.done_at, tz.value)}${m.late_min ? ' · ' + t('dk.late_n', { n: m.late_min }) : ''}${m.photos.length ? ' · ' + t('dk.w.photos_n', { n: m.photos.length }) : ''}`
  if (m.state === 'missed') return t('dk.st.missed')
  const how = m.method === 'photo' ? `${t('dk.photos_n', { n: m.min_photos })} · ${t(m.album ? 'dk.album_ok' : 'dk.live_only')}` : m.method === 'text' ? t('dk.m.text') : t('dk.w.tap_circle')
  return m.state === 'late' ? `${t('dk.st.late')} · ${how}` : m.at_time && m.state === 'soon' ? `${t('dk.w.time_now')} · ${how}` : how
}
async function act(fn: () => Promise<CkRun>) {
  busy.value = true; error.value = ''
  try { run.value = await fn(); if (sheet.value) sheet.value = run.value.marks?.find(m => m.id === sheet.value!.id) ?? null; void load() } catch (e) { error.value = ckError(e) }
  busy.value = false
}
async function done(m: CkMark, line = '') {
  const pos = await here()
  await act(() => post<CkRun>(`/work/checklist-marks/${m.id}?lang=${locale.value}`, { text: line, pos: pos.lat !== undefined ? [pos.lat, pos.lng] : null }))
  if (!error.value) { sheet.value = null; text.value = '' }
}
const undo = (m: CkMark) => act(() => del<CkRun>(`/work/checklist-marks/${m.id}?lang=${locale.value}`))
function tap(m: CkMark) {
  if (m.can_undo) return void undo(m)
  if (!doable(m)) return void openSheet(m)
  if (m.method === 'tick') return void done(m)
  openSheet(m)
}
function openSheet(m: CkMark) { sheet.value = m; text.value = m.text; error.value = ''; for (const id of [...m.refs, ...m.photos]) void loadPhoto(id, m.refs.includes(id) ? 'ref' : 'photo') }

// photos
const urls = ref<Record<string, string>>({})
async function loadPhoto(id: number, kind: 'ref' | 'photo') {
  const k = kind + id
  if (urls.value[k] !== undefined) return
  urls.value[k] = ''
  try { urls.value[k] = await blob(kind === 'ref' ? `/work/checklist-refs/${id}` : `/work/checklist-photos/${id}`) } catch { /* gone */ }
}
watch(sheet, m => { for (const id of m?.photos ?? []) void loadPhoto(id, 'photo') })
onBeforeUnmount(() => { for (const u of Object.values(urls.value)) if (u) URL.revokeObjectURL(u) })
const need = computed(() => sheet.value ? Math.max(0, sheet.value.min_photos - sheet.value.photos.length) : 0)
async function shoot(e: Event, album: boolean) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  const m = sheet.value, r = run.value
  if (!f || !m || !r || !day.value) return
  busy.value = true; error.value = ''
  try {
    const taken = new Date()
    const stamp = `${dayOf(taken.getTime(), tz.value)} ${hhmm(taken.toISOString(), tz.value)}`
    const photo = await watermark(f, [`${day.value.store} · ${session.user?.display_name ?? ''}`, `${stamp} · ${r.name} · ${m.name}`])
    await sendFile(`/work/checklist-marks/${m.id}/photos?taken_at=${encodeURIComponent(taken.toISOString())}${album ? '&album=1' : ''}`, 'checklist_photo', photo)
    await openRun(r.id, true)
  } catch (err) { error.value = ckError(err) }
  busy.value = false
}
async function dropPhoto(id: number) {
  if (!run.value) return
  try { await del(`/work/checklist-photos/${id}`); await openRun(run.value.id, true) } catch (e) { error.value = ckError(e) }
}
</script>

<template>
  <div class="ckw" data-testid="work-checklist">
    <!-- one time -->
    <template v-if="run">
      <div class="subbar ckw-head">
        <div class="row between"><button class="back" data-testid="ck-back" @click="run = null; sheet = null"><span class="rtl-flip">‹</span> {{ run.icon }} {{ run.name }}</button>
          <span class="tag" :data-done="run.done">{{ run.done }}/{{ run.total }}</span></div>
        <div class="small muted">{{ t('dk.starts_at', { at: hhmm(run.starts_at, tz) }) }} · <b>{{ t('dk.due_at', { at: hhmm(run.due_at, tz) }) }}</b> · {{ t('dk.split.' + run.split) }}</div>
        <div class="bar"><i :style="{ width: (run.total ? run.done / run.total * 100 : 0) + '%' }"></i></div>
      </div>
      <div class="section stack">
        <div v-if="run.state === 'upcoming'" class="banner info small">{{ t('dk.w.not_yet', { at: hhmm(run.starts_at, tz) }) }}</div>
        <div v-if="error && !sheet" class="banner bad small" data-testid="ck-work-error">{{ error }}</div>
        <div class="card ckmarks">
          <div v-for="m in marks" :key="m.id" class="ckmark" :class="m.state" :data-mark="m.name" :data-state="m.state">
            <span class="tm" :class="{ none: !m.at_time }">{{ m.at_time ? hhmm(m.at_time, tz) : '—' }}</span>
            <button class="circle" :class="stateClass(m.state)" :disabled="busy" :aria-label="m.name" data-act="tap" @click="tap(m)">
              <span v-if="m.status === 'done'">✓</span><span v-else-if="m.state === 'missed'">×</span></button>
            <button class="nm" @click="openSheet(m)"><b>{{ m.name }}</b><small>{{ markSub(m) }}</small></button>
            <button v-if="m.can_undo" class="btn small" data-act="undo" @click="undo(m)">{{ t('dk.w.undo') }}</button>
            <button v-else-if="doable(m) && m.method !== 'tick'" class="btn small go" :data-act="m.method" @click="openSheet(m)">{{ m.method === 'photo' ? t('dk.w.shoot') : t('dk.w.write') }}</button>
          </div>
        </div>
        <p class="small muted center">{{ t('dk.w.tip') }}</p>
      </div>
    </template>

    <!-- the day -->
    <div v-else class="section stack">
      <div v-if="day" class="card ckday" data-testid="ck-day">
        <div class="row between"><b>{{ t('dk.w.today', { day: dayTitle }) }}</b><span>{{ t('dk.w.done_of', { done: progress.done, total: progress.total }) }}</span></div>
        <div class="bar"><i :style="{ width: (progress.total ? progress.done / progress.total * 100 : 0) + '%' }"></i></div>
        <div class="small muted">{{ t('dk.w.left_of', { left: day.left, late: day.late }) }}</div>
      </div>
      <button v-if="day && day.left && firstOpen" class="ckbanner" :class="{ late: day.late }" data-testid="ck-banner" @click="openRun(firstOpen.id)">
        <span>{{ day.late ? t('dk.w.banner_late', { n: day.left, late: day.late }) : t('dk.w.banner', { n: day.left, at: hhmm(day.next_due, tz) }) }}</span><span>{{ t('dk.w.go') }} <span class="rtl-flip">›</span></span></button>
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <div v-if="day && !day.runs.length" class="card center muted" data-testid="ck-none">{{ day.any ? t('dk.w.none_today') : t('dk.w.none') }}</div>
      <div v-if="day" class="cktl">
        <template v-for="(r, i) in day.runs" :key="r.id || 'p' + r.checklist_id + '-' + r.seq">
          <div v-if="i === nowIndex" class="cknow"><span>{{ hhmm(day.now, tz) }}</span><i></i></div>
          <div class="ckrow" :class="r.state">
            <span class="tm">{{ hhmm(r.starts_at, tz) }}</span><span class="dot" :class="stateClass(r.state)"></span>
            <button class="card ckrun" :class="[r.state, { off: !r.id }]" :disabled="!r.id" :data-run="r.id" :data-name="r.name" :data-state="r.state" @click="openRun(r.id)">
              <span class="row between"><b>{{ r.icon }} {{ r.name }}</b><span class="tag" :class="stateClass(r.state)">{{ pill(r) }}</span></span>
              <span class="small muted">{{ runSub(r) }}</span></button>
          </div>
        </template>
        <div v-if="nowIndex === -1 && day.runs.length" class="cknow"><span>{{ hhmm(day.now, tz) }}</span><i></i></div>
      </div>
    </div>

    <!-- one item -->
    <div v-if="sheet && run" class="sheet-mask" @click.self="sheet = null">
      <div class="sheet" data-testid="ck-sheet">
        <div class="sheet-body stack">
          <div class="row between"><h2>{{ sheet.name }}</h2><span v-if="sheet.at_time" class="tag">{{ hhmm(sheet.at_time, tz) }}</span></div>
          <p v-if="sheet.note" class="note">{{ sheet.note }}</p>
          <div v-if="sheet.refs.length" class="stack0"><span class="small muted">{{ t('dk.w.refs') }}</span>
            <div class="ph"><img v-for="id in sheet.refs" :key="id" :src="urls['ref' + id] || undefined" alt="" /></div></div>
          <div v-if="sheet.photos.length" class="stack0"><span class="small muted">{{ t('dk.w.taken') }}</span>
            <div class="ph"><span v-for="id in sheet.photos" :key="id" class="pp"><img :src="urls['photo' + id] || undefined" alt="" />
              <button v-if="sheet.status !== 'done'" :aria-label="t('dk.delete')" @click="dropPhoto(id)">×</button></span></div></div>
          <div v-if="sheet.purged" class="small muted">{{ t('dk.purged', { n: sheet.purged }) }}</div>
          <div v-if="error" class="banner bad small" data-testid="ck-sheet-error">{{ error }}</div>
          <template v-if="doable(sheet)">
            <template v-if="sheet.method === 'photo'">
              <label v-if="sheet.photos.length < sheet.max_photos" class="btn primary block big" :class="{ disabled: busy }" data-testid="ck-shoot">
                {{ need ? t('dk.w.shoot_n', { n: need }) : t('dk.w.shoot_more') }}
                <input type="file" accept="image/*" capture="environment" hidden :disabled="busy" @change="shoot($event, false)" /></label>
              <label v-if="sheet.album && sheet.photos.length < sheet.max_photos" class="btn block">{{ t('dk.w.album') }}
                <input type="file" accept="image/*" hidden :disabled="busy" @change="shoot($event, true)" /></label>
              <button class="btn block big" :class="{ primary: !need }" :disabled="busy || need > 0" data-testid="ck-done" @click="done(sheet)">{{ t('dk.w.finish') }}</button>
            </template>
            <template v-else-if="sheet.method === 'text'">
              <textarea v-model="text" rows="3" maxlength="300" :placeholder="t('dk.w.text_ph')" data-testid="ck-text"></textarea>
              <button class="btn primary block big" :disabled="busy || !text.trim()" data-testid="ck-done" @click="done(sheet, text)">{{ t('dk.w.finish') }}</button>
            </template>
            <button v-else class="btn primary block big" :disabled="busy" data-testid="ck-done" @click="done(sheet)">{{ t('dk.w.finish') }}</button>
          </template>
          <div v-else-if="sheet.done_at" class="small muted">{{ markSub(sheet) }}<template v-if="sheet.text"> · “{{ sheet.text }}”</template></div>
          <p v-if="sheet.method === 'photo'" class="small muted">{{ t(sheet.album ? 'dk.w.photo_foot_album' : 'dk.w.photo_foot') }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ckw .bar { height: 6px; background: #efe7dc; border-radius: 99px; overflow: hidden; margin: 8px 0 4px; }
.ckw .bar i { display: block; height: 100%; background: var(--ok); border-radius: 99px; }
.ckday { display: grid; gap: 2px; }
.ckbanner { display: flex; justify-content: space-between; gap: 10px; width: 100%; border: 1px solid #f1c3a6; background: #fff4ec; color: #a23d0b; border-radius: 12px;
  padding: 10px 14px; font: inherit; font-weight: 600; cursor: pointer; text-align: start; }
.ckbanner.late { border-color: #efb4ab; background: #fdecea; color: #b42318; }
.cktl { display: grid; gap: 8px; }
.ckrow { display: grid; grid-template-columns: 46px 14px minmax(0, 1fr); gap: 8px; align-items: start; }
.ckrow .tm, .ckmark .tm { font-weight: 700; font-variant-numeric: tabular-nums; padding-top: 12px; font-size: 14px; }
.ckrow .dot { width: 12px; height: 12px; border-radius: 50%; margin-top: 16px; background: #d9cbb8; }
.dot.ok, .circle.ok { background: var(--ok); border-color: var(--ok); } .dot.warn, .circle.warn { background: #e0a43a; border-color: #e0a43a; }
.dot.bad { background: var(--bad); } .dot.dark, .circle.dark { background: #7a1f16; border-color: #7a1f16; } .dot.brand, .dot.info { background: var(--brand); }
.ckrun { display: grid; gap: 4px; text-align: start; width: 100%; font: inherit; cursor: pointer; margin: 0; }
.ckrun.late { border: 2px solid var(--bad); } .ckrun.soon, .ckrun.todo { border-inline-start: 4px solid var(--brand); }
.ckrun.done, .ckrun.late_done { opacity: .85; } .ckrun.off { opacity: .6; cursor: default; }
.tag.ok { background: #e6f2e2; color: #2f7a2a; } .tag.bad { background: #fbe3df; color: #b42318; } .tag.warn { background: #fdf0d5; color: #a15c07; }
.tag.dark { background: #7a1f16; color: #fff; } .tag.brand, .tag.info { background: var(--brand-soft); color: var(--brand-dark); }
.cknow { display: flex; align-items: center; gap: 8px; color: var(--bad); font-weight: 700; font-size: 12.5px; }
.cknow i { flex: 1; height: 2px; background: var(--bad); }
.ckw-head { display: grid; gap: 2px; }
.ckmarks { padding: 0; overflow: hidden; }
.ckmark { display: grid; grid-template-columns: 46px 34px minmax(0, 1fr) auto; gap: 8px; align-items: center; padding: 8px 12px; border-bottom: 1px solid var(--line); }
.ckmark .tm { padding-top: 0; } .ckmark .tm.none { color: #c9b8a4; font-weight: 400; }
.ckmark.soon { background: #fff4ec; box-shadow: inset 3px 0 0 var(--brand); } .ckmark.late { background: #fdecea; box-shadow: inset 3px 0 0 var(--bad); }
.circle { width: 30px; height: 30px; border-radius: 50%; border: 2px solid #c9b8a4; background: #fff; color: #fff; font-weight: 800; cursor: pointer; display: grid; place-items: center; padding: 0; }
.circle.bad { border-color: var(--bad); }
.nm { border: 0; background: none; text-align: start; font: inherit; display: grid; gap: 2px; cursor: pointer; padding: 0; min-width: 0; }
.nm small { color: var(--muted); }
.go { border-color: var(--brand); color: var(--brand-dark); }
.center { text-align: center; }
.note { white-space: pre-wrap; margin: 0; }
.stack0 { display: grid; gap: 6px; }
.ph { display: flex; gap: 8px; flex-wrap: wrap; }
.ph img { width: 110px; height: 110px; object-fit: cover; border-radius: 10px; background: #f3ebdf; }
.pp { position: relative; } .pp button { position: absolute; top: -6px; inset-inline-end: -6px; width: 24px; height: 24px; border-radius: 50%; border: 0; background: #2f1810; color: #fff; cursor: pointer; }
label.btn { text-align: center; cursor: pointer; } label.btn.disabled { opacity: .5; pointer-events: none; }
</style>
