<script setup lang="ts">
// The workbench's "清单" (docs/CHECKLIST_DESIGN.md §7, mockup 05, 06): the
// person's day in time order, one checklist with its items, and doing an
// item: a tick, a line, a number, ok or not, or photos taken now with the
// store, the name and the time burnt in. A manager also sees the whole store
// (mockup 09). The back office's "我的清单" drawer shows it too (desk: no
// position, and photos are taken on the phone, §7.5).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import QRCode from 'qrcode'
import { blob, del, get, post } from '../../api'
import { sendFile } from '../../directUpload'
import { locale, t } from '../../i18n'
import { can, currentRole, session } from '../../session'
import { useLive } from '../../live'
import { openTurns } from '../../retry'
import { answerText, ckAttention, ckError, hhmm, markName, outOfRange, rangeText, stateClass, stockItem, tickItem, withUnit, type CkBoard, type CkHow, type CkMark, type CkRun, type WorkDay } from '../../checklist'
import { stockCan } from '../../stockActs'
import { here } from './duty'
import { watermark } from './proofPhoto'
import { ckQueue, ownCkQueue, queueMark, queuedIn, sendCkQueue } from './ckOffline'
import { dayOf, weekday } from '../staff/time'
import CkReview from '../checklist/CkReview.vue'
import './strings'
import '../checklist/strings'
import '../checklist/strings2'
import '../checklist/strings3'

const props = defineProps<{ active: boolean; openRun?: number | null; openMark?: number | null; desk?: boolean; scan?: string | null }>()
const emit = defineEmits<{ count: [n: number, late: number, next: string | null]; any: [yes: boolean] }>()
const via = props.desk ? '&via=desk' : ''
const router = useRouter()
// "怎么做" (§5.4): the training manual hung on the item, opened at its step
// (the back office's reader from "我的清单", the workbench's on a phone)
const howText = (h: CkHow) => h.step_no ? t('dk.how.step', { n: h.step_no, t: h.step_title ?? '' }) : h.title
function openHow(h: CkHow) {
  void router.push({ path: props.desk ? `/merchant/training/read/${h.manual_id}` : `/work/training/${h.manual_id}`, query: h.step ? { step: String(h.step) } : {} })
}
const bid = session.branchId!
const day = ref<WorkDay | null>(null)
const run = ref<CkRun | null>(null)
const sheet = ref<CkMark | null>(null)
const error = ref('')
const busy = ref(false)
const text = ref('')
const tz = computed(() => day.value?.timezone ?? 'Asia/Manila')

// a manager's "全店" (mockup 09): the store's day, what needs a look, photos to look at
const boss = !props.desk && can('checklist.view')
const manage = can('checklist.manage')
const view = ref<'mine' | 'store'>('mine')
const store = ref<CkBoard | null>(null)

async function load() {
  const d = await get<WorkDay>(`/work/checklists?branch=${bid}&lang=${locale.value}`)
  day.value = d
  if (!props.desk && ckQueue.ops.length) void flush()
  if (boss && (view.value === 'store' || !store.value)) store.value = await get<CkBoard>(`/merchant/branches/${bid}/checklists/today`).catch(() => store.value)
  emit('count', d.left, d.late, d.next_due); emit('any', d.any || d.runs.length > 0 || !!store.value?.any)
  if (run.value) {
    const fresh = d.runs.find(r => r.id === run.value!.id)
    if (fresh) await openRun(fresh.id, true)
  }
}
// every read goes through refreshNow: it keeps what a read failed with (the
// signal can go while the read after a tick is on its way), where a bare
// load() left a rejection nobody handled
const { refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, load)
const timer = setInterval(() => { void refreshNow() }, 60000)
onBeforeUnmount(() => clearInterval(timer))
watch(locale, () => { void refreshNow() })
watch(() => props.active, on => { if (on) void refreshNow() })

// runTurn: only the last time asked for is shown, and a quiet refresh only
// writes back into the time still open: one that comes back after 返回 or
// 全店 does not open the time again (review 5b80f72 F03-9).
// A quiet refresh takes no turn of the person's: one that started after they
// opened another time (a scan, a reminder) used to throw that open away
// (review R11 F03-9).
const runTurn = openTurns()
function closeRun() { runTurn.close(); run.value = null; sheet.value = null }
async function openRun(id: number, quiet = false, mark: number | null = null) {
  if (!id) return
  const mine = quiet ? runTurn.refresh() : runTurn.open()
  try {
    const r = await get<CkRun>(`/work/checklist-runs/${id}?lang=${locale.value}`)
    if (!mine() || (quiet && run.value?.id !== id)) return
    overlayQueued(r)
    run.value = r; view.value = 'mine'
    if (sheet.value) sheet.value = r.marks?.find(m => m.id === sheet.value!.id) ?? null
    const m = mark ? r.marks?.find(x => x.id === mark) : null
    if (m) openSheet(m)
    if (!quiet) error.value = ''
  } catch (e) { if (!quiet && mine()) error.value = ckError(e) }
}
// a reminder opens the time it is about; the desk's code an item of it
watch(() => [props.openRun, props.openMark] as const, ([id, mark]) => { if (id) void openRun(id, false, mark ?? null) }, { immediate: true })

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
  if (m.status === 'skipped') return m.text ? t('dk.skip_why', { why: m.text }) : t('dk.st.skipped')
  if (m.done_at) {
    const said = answerText(m)
    return `${m.done_by_name} ${hhmm(m.done_at, tz.value)}${m.late_min ? ' · ' + t('dk.late_n', { n: m.late_min }) : ''}${m.photos.length ? ' · ' + t('dk.w.photos_n', { n: m.photos.length }) : ''}${said ? ' · ' + said : ''}${m.offline ? ' · ' + t('dk.flag.offline') : ''}${m.watched ? ' · ' + t('dk.watched') : ''}`
  }
  if (m.state === 'missed') return t('dk.st.missed')
  const how = m.method === 'photo' ? `${t('dk.photos_n', { n: m.min_photos })} · ${t(m.album ? 'dk.album_ok' : 'dk.live_only')}`
    : m.method === 'text' ? t('dk.m.text') : m.method === 'number' ? (rangeText(m.low, m.high, m.unit) ? t('dk.w.normal', { r: rangeText(m.low, m.high, m.unit) }) : t('dk.m.number'))
      : m.method === 'okfail' ? t('dk.m.okfail') : m.method === 'scan' ? t('dk.w.scan_sub')
        : stockItem(m) ? stockSub(m) : t('dk.w.tap_circle')
  return m.state === 'late' ? `${t('dk.st.late')} · ${how}` : m.at_time && m.state === 'soon' ? `${t('dk.w.time_now')} · ${how}` : how
}
// an item sent back: who and why, and the redo waiting for it
const returnedOf = (m: CkMark) => m.redo_of ? run.value?.marks?.find(x => x.id === m.redo_of) ?? null : null
const returned = computed(() => (run.value?.marks ?? []).filter(m => m.redo_of && m.status !== 'done' && m.status !== 'skipped'))
const actLabel = (m: CkMark) => m.method === 'photo' ? (m.redo_of ? t('dk.w.reshoot') : t('dk.w.shoot')) : m.method === 'number' ? t('dk.w.fill')
  : m.method === 'okfail' ? t('dk.w.answer') : m.method === 'scan' ? t('dk.m.scan') : m.method === 'count' ? t('dk.w.go_count')
    : m.method === 'receive' ? t('dk.w.go_receive') : m.method === 'template' ? t(m.stock?.tpl_id ? 'dk.w.go_tpl' : 'dk.w.go_tpl_plain') : t('dk.w.write')
// what a stock item asks for: the sheet to count, goods in, a document from a template
function stockSub(m: CkMark) {
  if (m.method === 'count') return t('dk.w.count_sub', { name: m.stock!.sheet || t('dk.stock.any') })
  if (m.method !== 'template') return t('dk.w.receive_sub')
  return m.stock!.tpl_id ? t('dk.w.tpl_sub', { name: m.stock!.tpl_name ?? '' }) : t('dk.w.tpl_missing', { name: m.stock!.tpl_name ?? '' })
}
// a template item's document is made here: the workbench makes goods in and write-offs only (§13.6)
const tplHere = (m: CkMark) => m.method !== 'template' || props.desk || m.stock?.tpl_kind === 'receive' || m.stock?.tpl_kind === 'waste'
// a count or goods-in item (docs/INVENTORY_DESIGN.md §27.7) opens 库存: on
// the workbench under 我的 (for whoever does the store's 库存日常), on the
// desk the back office's page; handing the count in ticks it
// (the workbench person ticked for that: counting, taking goods in, writing off; Q15)
const stockOk = (m: CkMark) => props.desk ? can('inventory.daily')
  : stockCan(currentRole(), m.method === 'count' ? 'count' : m.method === 'template' && m.stock?.tpl_kind === 'waste' ? 'waste' : 'receive')
function goStock(m: CkMark) {
  const count = m.method === 'count'
  if (m.method === 'template') return goTemplate(m)
  if (props.desk) {
    void router.push(count ? { path: '/merchant/stock/count', query: m.stock?.sheet_id ? { sheet: String(m.stock.sheet_id) } : {} }
      : { path: '/merchant/stock/receive', query: { new: '1' } })
    return
  }
  sheet.value = null
  void router.push({ path: '/work', query: { tab: 'me', stock: count ? (m.stock?.sheet_id ? 'count:' + m.stock.sheet_id : 'count') : 'receive', at: String(Date.now()) } })
}
// a template item (§13.6): the document filled from the store's template;
// on the desk the back office's page, on the workbench under 我的
function goTemplate(m: CkMark) {
  const kind = m.stock?.tpl_kind ?? 'receive'
  const tpl = String(m.stock?.tpl_id ?? 0)
  if (props.desk) {
    const path = kind === 'receive' ? '/merchant/stock/receive' : kind === 'waste' ? '/merchant/stock/waste' : '/merchant/stock/transfer'
    void router.push({ path, query: { new: kind, tpl, mark: String(m.id) } })
    return
  }
  sheet.value = null
  void router.push({ path: '/work', query: { tab: 'me', stock: `tpl:${kind}:${tpl}:${m.id}`, at: String(Date.now()) } })
}
async function act(fn: () => Promise<CkRun>) {
  busy.value = true; error.value = ''
  try { run.value = await fn(); if (sheet.value) sheet.value = run.value.marks?.find(m => m.id === sheet.value!.id) ?? null; void refreshNow() } catch (e) { error.value = ckError(e) }
  busy.value = false
}
async function done(m: CkMark, line = '', extra: Record<string, unknown> = {}) {
  // busy from the tap on: finding the place can take a few seconds, and a
  // second tap then sent it twice or undid it (review 5b80f72 F03-28)
  if (busy.value) return
  busy.value = true; error.value = ''
  const pos = props.desk ? {} as { lat?: number; lng?: number } : await here()
  const body = { text: line, pos: pos.lat !== undefined ? [pos.lat, pos.lng] : null, ...extra }
  try {
    run.value = await post<CkRun>(`/work/checklist-marks/${m.id}?lang=${locale.value}${via}`, body)
    if (sheet.value) sheet.value = run.value.marks?.find(x => x.id === sheet.value!.id) ?? null
    void refreshNow()
  } catch (e) {
    // no signal: kept on the phone and sent later with this time (§7.7); photos need signal
    if (!props.desk && (e as { code?: string }).code === 'NETWORK' && m.method !== 'photo' && m.method !== 'scan' && run.value) {
      queueMark(run.value.id, m.id, markName(m), body)
      overlayQueued(run.value)
      offlineNote.value = t('dk.w.offline_kept')
    } else error.value = ckError(e)
  }
  busy.value = false
  if (!error.value) { sheet.value = null; text.value = '' }
}

// ---- offline (§7.7) ----
const offlineNote = ref('')
if (!props.desk) ownCkQueue(session.user?.id ?? 0)
// an item waiting to be sent shows as done on this phone
function overlayQueued(r: CkRun) {
  const q = queuedIn(r.id)
  if (!q.size) return
  for (const m of r.marks ?? []) {
    if (!q.has(m.id) || m.status === 'done') continue
    m.status = 'done'; m.state = 'done'; m.offline = true
    m.done_by_name = session.user?.display_name ?? ''; m.done_at = new Date().toISOString()
    r.done++
  }
}
let flushing = false
async function flush() {
  if (flushing) return
  flushing = true
  try {
    const rejected = await sendCkQueue()
    if (rejected.length) error.value = t('dk.w.offline_refused', { name: rejected[0].no, why: ckError({ code: rejected[0].code, message: rejected[0].message }) })
    if (!queuedIn(run.value?.id ?? 0).size) offlineNote.value = ''
  } finally { flushing = false }
}
const onOnline = () => { void flush().then(() => refreshNow()) }
window.addEventListener('online', onOnline)
onBeforeUnmount(() => window.removeEventListener('online', onOnline))
const undo = (m: CkMark) => act(() => del<CkRun>(`/work/checklist-marks/${m.id}?lang=${locale.value}`))

// a number, ok or not (§7.4): out of range or "not ok" needs what was done about it
// v-model on a number input gives a number, or '' when empty
const num = ref<number | string>('')
const answer = ref<boolean | null>(null)
const fix = ref<number | null>(null)
const numVal = computed(() => String(num.value).trim() === '' || isNaN(Number(num.value)) ? null : Number(num.value))
const abnormalNow = computed(() => {
  const m = sheet.value
  if (!m) return false
  if (m.method === 'number') return numVal.value !== null && outOfRange(numVal.value, m.low, m.high)
  if (m.method === 'okfail') return answer.value === false
  return false
})
const canFinish = computed(() => {
  const m = sheet.value
  if (!m || busy.value) return false
  if (m.method === 'number' && numVal.value === null) return false
  if (m.method === 'okfail' && answer.value === null) return false
  if (abnormalNow.value) return fix.value !== null || !!text.value.trim() || (m.method === 'okfail' && m.photos.length > 0)
  return true
})
function finish(m: CkMark) {
  const extra: Record<string, unknown> = {}
  if (m.method === 'number') extra.value = numVal.value
  if (m.method === 'okfail') extra.ok = answer.value
  if (abnormalNow.value && fix.value !== null) extra.fix = fix.value
  return done(m, text.value.trim(), extra)
}
// an item that may be skipped: one of its reasons, or a line
const skipping = ref(false)
const skipText = ref('')
async function skip(m: CkMark, reason: number | null) {
  await act(() => post<CkRun>(`/work/checklist-marks/${m.id}/skip?lang=${locale.value}`, reason === null ? { text: skipText.value.trim() } : { reason }))
  if (!error.value) { sheet.value = null; skipping.value = false; skipText.value = '' }
}

// on the desk, a photo is taken on the phone: a code to scan opens the item there
const qr = ref('')
watch(() => props.desk && sheet.value?.method === 'photo' ? sheet.value : null, async m => {
  qr.value = m && run.value ? await QRCode.toDataURL(`${location.origin}/work?tab=checklist&run=${run.value.id}&mark=${m.id}`, { width: 220, margin: 1 }).catch(() => '') : ''
})
function tap(m: CkMark) {
  if (busy.value) return
  if (m.can_undo) return void undo(m)
  if (!doable(m)) return void openSheet(m)
  if (tickItem(m)) return void done(m)
  openSheet(m)
}
function openSheet(m: CkMark) {
  sheet.value = m; text.value = m.status === 'done' ? m.text : ''; error.value = ''
  num.value = ''; answer.value = null; fix.value = null; skipping.value = false; skipText.value = ''
  for (const id of [...m.refs, ...m.photos]) void loadPhoto(id, m.refs.includes(id) ? 'ref' : 'photo')
  for (const id of returnedOf(m)?.photos ?? []) void loadPhoto(id, 'photo')
}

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
    const { photo, hash } = await watermark(f, [`${day.value.store} · ${session.user?.display_name ?? ''}`, `${stamp} · ${r.name} · ${m.name}`])
    // when the picture itself was shot (an old one picked instead of taken now is flagged, §10)
    const shot = (f as File).lastModified ? `&shot_at=${encodeURIComponent(new Date((f as File).lastModified).toISOString())}` : ''
    await sendFile(`/work/checklist-marks/${m.id}/photos?taken_at=${encodeURIComponent(taken.toISOString())}${album ? '&album=1' : ''}${shot}&ph=${hash}`, 'checklist_photo', photo)
    await openRun(r.id, true)
  } catch (err) { error.value = ckError(err) }
  busy.value = false
}
// ---- the whole store (a manager) ----
const storeLeft = computed(() => store.value ? store.value.counts.total - store.value.counts.done - store.value.counts.skipped : 0)
const storeAtt = computed(() => ckAttention(store.value?.runs ?? []))
const toLook = computed(() => (store.value?.photos ?? []).filter(p => {
  const m = store.value?.runs.find(r => r.id === p.run_id)?.marks?.find(x => x.id === p.mark_id)
  return m && m.status === 'done' && !m.review
}).filter((p, i, a) => a.findIndex(x => x.mark_id === p.mark_id) === i))
const notice = ref('')
async function showStore() {
  view.value = 'store'; closeRun(); notice.value = ''
  store.value = await get<CkBoard>(`/merchant/branches/${bid}/checklists/today`).catch(e => { error.value = ckError(e); return store.value })
  for (const p of toLook.value) void loadStorePhoto(p.id)
}
const storeUrls = ref<Record<number, string>>({})
async function loadStorePhoto(id: number) {
  if (storeUrls.value[id] !== undefined) return
  storeUrls.value[id] = ''
  try { storeUrls.value[id] = await blob(`/merchant/branches/${bid}/checklist-photos/${id}`) } catch { /* gone */ }
}
watch(toLook, ps => { for (const p of ps) void loadStorePhoto(p.id) })
onBeforeUnmount(() => { for (const u of Object.values(storeUrls.value)) if (u) URL.revokeObjectURL(u) })
async function remindRun(r: CkRun) {
  error.value = ''; notice.value = ''
  try { const x = await post<{ people: number }>(`/merchant/branches/${bid}/checklist-runs/${r.id}/remind`); notice.value = t('dk.reminded', { n: x.people }) } catch (e) { error.value = ckError(e) }
}
const looking = ref<{ run: CkRun; mark: CkMark } | null>(null)
function lookAt(runID: number, markID: number) {
  const r = store.value?.runs.find(x => x.id === runID)
  const m = r?.marks?.find(x => x.id === markID)
  if (r && m) looking.value = { run: r, mark: m }
}
async function looked(note: string) { looking.value = null; notice.value = note; await showStore() }
const storeWho = (r: CkRun) => (r.user_id ? [r.user_id] : r.assignees).map(id => store.value?.people.find(p => p.id === id)?.name).filter(Boolean).join('、')

// ---- scanning the code where an item is done (§5.4) ----
const scanNote = ref('')
async function doScan(code: string) {
  code = code.trim().toUpperCase()
  if (!code || props.desk) return
  busy.value = true; error.value = ''; scanNote.value = ''
  try {
    const pos = await here()
    const x = await post<{ run_id: number; mark_id: number }>(`/work/checklist-scan?branch=${bid}`, { code, pos: pos.lat !== undefined ? [pos.lat, pos.lng] : null })
    sheet.value = null
    // not quiet: the time is not open yet, and a quiet one only refreshes an open one
    await openRun(x.run_id)
    const m = run.value?.marks?.find(y => y.id === x.mark_id)
    scanNote.value = t('dk.w.scanned', { name: m ? markName(m) : '' })
    void refreshNow()
  } catch (e) { error.value = ckError(e) }
  busy.value = false
  // the code was done: a reload does not do it again
  if (location.search.includes('scan=')) history.replaceState(history.state, '', location.pathname + '?tab=checklist')
}
watch(() => props.scan, c => { if (c) void doScan(c) }, { immediate: true })
const typed = ref('')
// the phone's own reader where the browser has one; else the camera app opens the link
const canDetect = typeof window !== 'undefined' && 'BarcodeDetector' in window
const scanning = ref(false)
const video = ref<HTMLVideoElement | null>(null)
let stream: MediaStream | null = null
let looking4 = false
const codeOf = (raw: string) => { try { return new URL(raw).searchParams.get('scan') } catch { return /^[A-Z0-9]{8}$/i.test(raw.trim()) ? raw.trim() : null } }
async function startScan() {
  error.value = ''
  try {
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } })
    scanning.value = true
    await nextTick()
    if (!video.value) return stopScan()
    video.value.srcObject = stream
    await video.value.play()
    const det = new (window as unknown as { BarcodeDetector: new (o: object) => { detect(v: HTMLVideoElement): Promise<{ rawValue: string }[]> } }).BarcodeDetector({ formats: ['qr_code'] })
    looking4 = true
    while (looking4 && video.value) {
      const found = await det.detect(video.value).catch(() => [])
      const code = found.length ? codeOf(found[0].rawValue) : null
      if (code) { stopScan(); await doScan(code); return }
      await new Promise(r => setTimeout(r, 300))
    }
  } catch { error.value = t('dk.w.scan_no_camera'); stopScan() }
}
function stopScan() {
  looking4 = false; scanning.value = false
  for (const tr of stream?.getTracks() ?? []) tr.stop()
  stream = null
}
onBeforeUnmount(stopScan)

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
        <div class="row between"><button class="back" data-testid="ck-back" @click="closeRun"><span class="rtl-flip">‹</span> {{ run.icon }} {{ run.name }}</button>
          <span class="tag" :data-done="run.done">{{ run.done }}/{{ run.total }}</span></div>
        <div class="small muted">{{ t('dk.starts_at', { at: hhmm(run.starts_at, tz) }) }} · <b>{{ t('dk.due_at', { at: hhmm(run.due_at, tz) }) }}</b> · {{ t('dk.split.' + run.split) }}</div>
        <div class="bar"><i :style="{ width: (run.total ? run.done / run.total * 100 : 0) + '%' }"></i></div>
      </div>
      <div class="section stack">
        <div v-if="run.state === 'upcoming'" class="banner info small">{{ t('dk.w.not_yet', { at: hhmm(run.starts_at, tz) }) }}</div>
        <button v-for="m in returned" :key="'rb' + m.id" class="ckret" data-testid="ck-returned" @click="openSheet(m)">
          <span>↺ {{ t('dk.sent_back', { who: returnedOf(m)?.review_by ?? '', why: m.name }) }}</span><b>{{ t('dk.w.before_at', { at: hhmm(m.due_at, tz) }) }}</b></button>
        <div v-if="error && !sheet" class="banner bad small" data-testid="ck-work-error">{{ error }}</div>
        <div v-if="scanNote" class="banner ok small" data-testid="ck-scanned">{{ scanNote }}</div>
        <div v-if="offlineNote" class="banner warn small" data-testid="ck-offline">{{ offlineNote }}</div>
        <div class="card ckmarks">
          <div v-for="m in marks" :key="m.id" class="ckmark" :class="m.state" :data-mark="m.name" :data-state="m.state">
            <span class="tm" :class="{ none: !m.at_time }">{{ m.at_time ? hhmm(m.at_time, tz) : '—' }}</span>
            <button class="circle" :class="stateClass(m.state)" :disabled="busy" :aria-label="m.name" data-act="tap" @click="tap(m)">
              <span v-if="m.state === 'returned'">↺</span><span v-else-if="m.status === 'done'">✓</span><span v-else-if="m.state === 'missed'">×</span>
              <span v-else-if="m.status === 'skipped'">–</span></button>
            <button class="nm" @click="openSheet(m)"><b>{{ markName(m) }} <span v-if="m.state === 'returned'" class="tag bad">{{ t('dk.st.returned') }}</span>
              <span v-else-if="m.abnormal" class="tag warn">{{ t('dk.st.abnormal') }}</span>
              <span v-if="m.how" class="hw" :title="t('dk.how')" data-f="has-how">📖</span></b><small :class="{ abnt: m.abnormal }">{{ markSub(m) }}</small></button>
            <button v-if="m.can_undo" class="btn small" data-act="undo" @click="undo(m)">{{ t('dk.w.undo') }}</button>
            <button v-else-if="doable(m) && !tickItem(m)" class="btn small go" :data-act="m.method" @click="openSheet(m)">{{ actLabel(m) }}</button>
          </div>
        </div>
        <p class="small muted center">{{ t('dk.w.tip') }}</p>
      </div>
    </template>

    <!-- the whole store: a manager's -->
    <div v-else-if="view === 'store'" class="section stack" data-testid="ck-store">
      <div class="seg2"><button data-view="mine" @click="view = 'mine'">{{ t('dk.w.mine') }}</button><button class="on" data-view="store">{{ t('dk.w.store') }}</button></div>
      <div v-if="store" class="card ckday">
        <div class="row between"><b>{{ t('dk.w.store_today') }}</b><span>{{ t('dk.w.store_done', { done: store.counts.done, total: store.counts.total + store.counts.upcoming }) }}</span></div>
        <div class="bar"><i :style="{ width: (store.counts.total + store.counts.upcoming ? store.counts.done / (store.counts.total + store.counts.upcoming) * 100 : 0) + '%' }"></i></div>
        <div class="chips2">
          <span v-if="store.counts.overdue" class="tag bad">{{ t('dk.st.late') }} {{ store.counts.overdue }}</span>
          <span v-if="store.counts.missed" class="tag dark">{{ t('dk.st.missed') }} {{ store.counts.missed }}</span>
          <span v-if="store.counts.abnormal" class="tag warn">{{ t('dk.st.abnormal') }} {{ store.counts.abnormal }}</span>
          <span class="tag">{{ t('dk.w.to_look', { n: store.counts.to_look }) }}</span>
          <span v-if="storeLeft" class="tag">{{ t('dk.w.left_n', { n: storeLeft }) }}</span>
        </div>
      </div>
      <div v-if="store?.day_off" class="banner warn small">{{ t('dk.off.banner', { reason: store.day_off.reason || '—', by: store.day_off.by }) }}</div>
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <div v-if="notice" class="banner ok small" data-testid="ck-store-notice">{{ notice }}</div>
      <b v-if="storeAtt.length" class="small muted">{{ t('dk.attention') }}</b>
      <div v-for="a in storeAtt" :key="a.key" class="card ckatt" :class="a.kind" :data-kind="a.kind" :data-mark="a.mark?.name">
        <div class="row between"><b>{{ a.run.icon }} {{ a.mark ? markName(a.mark) : a.run.name }} <template v-if="!a.mark">{{ hhmm(a.run.starts_at, tz) }}</template></b>
          <button v-if="a.kind === 'late'" class="btn small" @click="remindRun(a.run)">{{ t('dk.remind_short') }}</button>
          <button v-else-if="a.mark && (a.kind === 'abnormal' || manage)" class="btn small" data-act="look" @click="lookAt(a.run.id, a.mark.id)">{{ a.kind === 'missed' ? t('dk.rv.note_btn') : t('dk.look') }}</button></div>
        <div class="small">
          <span class="tag" :class="a.kind === 'abnormal' ? 'warn' : stateClass(a.kind)">{{ a.kind === 'late' ? t('dk.overdue_n', { n: a.run.late_min }) : t('dk.st.' + a.kind) }}</span>
          <template v-if="a.kind === 'late'"> {{ a.run.done }}/{{ a.run.total }} · {{ storeWho(a.run) }}</template>
          <template v-else-if="a.kind === 'abnormal' && a.mark"> {{ [a.mark.done_by_name, answerText(a.mark)].filter(Boolean).join(' · ') }}</template>
          <template v-else-if="a.mark"> {{ a.run.name }} · {{ t('dk.due_at', { at: hhmm(a.mark.due_at, tz) }) }}</template></div>
      </div>
      <p v-if="store && !storeAtt.length" class="small muted center">{{ t('dk.attention_none') }}</p>
      <b class="small muted">{{ t('dk.w.to_look', { n: toLook.length }) }}</b>
      <div class="ckwall2">
        <button v-for="p in toLook" :key="p.id" class="ckph2" :data-photo="p.id" @click="lookAt(p.run_id, p.mark_id)">
          <img :src="storeUrls[p.id] || undefined" alt="" /><span>{{ p.by }} {{ hhmm(p.taken_at, tz) }}</span></button>
      </div>
      <p v-if="store && !toLook.length" class="small muted center">{{ t('dk.w.to_look_none') }}</p>
    </div>

    <!-- the day -->
    <div v-else class="section stack">
      <div v-if="boss" class="seg2"><button class="on" data-view="mine">{{ t('dk.w.mine') }}</button><button data-view="store" data-testid="ck-view-store" @click="showStore">{{ t('dk.w.store') }}</button></div>
      <div v-if="day" class="card ckday" data-testid="ck-day">
        <div class="row between"><b>{{ t('dk.w.today', { day: dayTitle }) }}</b><span>{{ t('dk.w.done_of', { done: progress.done, total: progress.total }) }}</span></div>
        <div class="bar"><i :style="{ width: (progress.total ? progress.done / progress.total * 100 : 0) + '%' }"></i></div>
        <div class="small muted">{{ t('dk.w.left_of', { left: day.left, late: day.late }) }}</div>
      </div>
      <button v-if="day && day.left && firstOpen" class="ckbanner" :class="{ late: day.late }" data-testid="ck-banner" @click="openRun(firstOpen.id)">
        <span>{{ day.late ? t('dk.w.banner_late', { n: day.left, late: day.late }) : t('dk.w.banner', { n: day.left, at: hhmm(day.next_due, tz) }) }}</span><span>{{ t('dk.w.go') }} <span class="rtl-flip">›</span></span></button>
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <div v-if="ckQueue.ops.length && !desk" class="banner warn small" data-testid="ck-queued">{{ t('dk.w.queued_n', { n: ckQueue.ops.length }) }}</div>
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
          <div class="row between"><h2>{{ markName(sheet) }}</h2><span v-if="sheet.at_time" class="tag">{{ hhmm(sheet.at_time, tz) }}</span></div>
          <p v-if="sheet.note" class="note">{{ sheet.note }}</p>
          <button v-if="sheet.how" class="howbtn" data-testid="ck-how" @click="openHow(sheet.how)">
            <span>📖</span><span class="grow"><b>{{ t('dk.how') }}</b><small>{{ sheet.how.step_no ? sheet.how.title + ' · ' + howText(sheet.how) : sheet.how.title }}</small></span><span class="rtl-flip">›</span></button>
          <div v-if="returnedOf(sheet)" class="ckback small" data-testid="ck-sent-back">
            <b>{{ t('dk.sent_back', { who: returnedOf(sheet)!.review_by, why: returnedOf(sheet)!.review_note }) }}</b>
            <div v-if="returnedOf(sheet)!.photos.length" class="ph sm"><img v-for="id in returnedOf(sheet)!.photos" :key="id" :src="urls['photo' + id] || undefined" alt="" /></div>
            <span class="muted">{{ t('dk.w.old_kept') }}</span></div>
          <div v-if="sheet.refs.length" class="stack0"><span class="small muted">{{ t('dk.w.refs') }}</span>
            <div class="ph"><img v-for="id in sheet.refs" :key="id" :src="urls['ref' + id] || undefined" alt="" /></div></div>
          <div v-if="sheet.photos.length" class="stack0"><span class="small muted">{{ t('dk.w.taken') }}</span>
            <div class="ph"><span v-for="id in sheet.photos" :key="id" class="pp"><img :src="urls['photo' + id] || undefined" alt="" />
              <button v-if="sheet.status !== 'done'" :aria-label="t('dk.delete')" @click="dropPhoto(id)">×</button></span></div></div>
          <div v-if="sheet.purged" class="small muted">{{ t('dk.purged', { n: sheet.purged }) }}</div>
          <div v-if="error" class="banner bad small" data-testid="ck-sheet-error">{{ error }}</div>
          <template v-if="doable(sheet)">
            <template v-if="sheet.method === 'photo' && desk">
              <div class="deskqr" data-testid="ck-desk-qr"><img v-if="qr" :src="qr" alt="" /><span>{{ t('dk.w.desk_photo') }}</span></div>
            </template>
            <template v-else-if="sheet.method === 'photo'">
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
            <template v-else-if="sheet.method === 'number' || sheet.method === 'okfail'">
              <div v-if="sheet.method === 'number'" class="numrow">
                <input v-model="num" type="number" step="any" inputmode="decimal" :class="{ out: abnormalNow }" :placeholder="t('dk.w.number_ph')" data-testid="ck-number" />
                <span v-if="sheet.unit" class="unit">{{ sheet.unit }}</span></div>
              <div v-if="sheet.method === 'number' && rangeText(sheet.low, sheet.high, sheet.unit)" class="small muted">{{ t('dk.w.normal', { r: rangeText(sheet.low, sheet.high, sheet.unit) }) }}</div>
              <div v-if="sheet.method === 'okfail'" class="okrow">
                <button :class="{ on: answer === true }" class="okb" data-ok="1" @click="answer = true">✓ {{ t('dk.ok') }}</button>
                <button :class="{ on: answer === false }" class="abb" data-ok="0" @click="answer = false">! {{ t('dk.abn') }}</button></div>
              <div v-if="abnormalNow" class="ckabn" data-testid="ck-abnormal">
                <b>{{ sheet.method === 'number' ? t('dk.w.out', { v: withUnit(numVal, sheet.unit), r: rangeText(sheet.low, sheet.high, sheet.unit) }) : t('dk.w.abn_title') }}</b>
                <span class="small">{{ t('dk.w.what_done') }}</span>
                <div v-if="sheet.fixes.length" class="fixes"><button v-for="(f, i) in sheet.fixes" :key="i" :class="{ on: fix === i }" :data-fix="i" @click="fix = fix === i ? null : i">{{ f }}</button></div>
                <textarea v-model="text" rows="2" maxlength="300" :placeholder="t('dk.w.abn_ph')" data-testid="ck-fix-text"></textarea>
                <template v-if="sheet.method === 'okfail' && !desk">
                  <div v-if="sheet.photos.length" class="ph sm"><span v-for="id in sheet.photos" :key="id" class="pp"><img :src="urls['photo' + id] || undefined" alt="" />
                    <button :aria-label="t('dk.delete')" @click="dropPhoto(id)">×</button></span></div>
                  <label v-if="sheet.photos.length < sheet.max_photos" class="btn block" :class="{ disabled: busy }">📷 {{ t('dk.w.abn_photo') }}
                    <input type="file" accept="image/*" capture="environment" hidden :disabled="busy" @change="shoot($event, false)" /></label></template>
                <span v-if="sheet.retest_min" class="small">{{ t('dk.w.retest_hint', { n: sheet.retest_min }) }}</span>
                <span class="small muted">{{ t('dk.w.boss_hears') }}</span>
              </div>
              <button class="btn primary block big" :disabled="!canFinish" data-testid="ck-done" @click="finish(sheet)">{{ t('dk.w.finish') }}</button>
            </template>
            <template v-else-if="sheet.method === 'scan'">
              <div class="ckscan small" data-testid="ck-scan-hint">▦ {{ t(desk ? 'dk.w.scan_desk' : 'dk.w.scan_hint') }}</div>
              <template v-if="!desk">
                <button v-if="canDetect && !scanning" class="btn primary block big" :disabled="busy" data-testid="ck-scan-now" @click="startScan">{{ t('dk.w.scan_now') }}</button>
                <div v-if="scanning" class="scanbox"><video ref="video" playsinline muted></video>
                  <button class="btn block" @click="stopScan">{{ t('dk.w.scan_stop') }}</button></div>
                <form class="row gap" @submit.prevent="doScan(typed)"><input v-model="typed" maxlength="8" autocapitalize="characters" :placeholder="t('dk.w.scan_code_ph')" data-testid="ck-scan-code" />
                  <button class="btn" :disabled="busy || typed.trim().length !== 8" data-testid="ck-scan-ok">{{ t('dk.w.scan_ok') }}</button></form>
              </template>
            </template>
            <template v-else-if="stockItem(sheet)">
              <div class="ckscan small" data-testid="ck-stock-hint">{{ stockSub(sheet) }}</div>
              <div v-if="!stockOk(sheet)" class="banner warn small">{{ t('dk.w.no_daily') }}</div>
              <button v-if="tplHere(sheet)" class="btn primary block big" :disabled="busy || !stockOk(sheet)" data-testid="ck-go-stock" @click="goStock(sheet)">{{ actLabel(sheet) }}</button>
              <div v-else class="small muted" data-testid="ck-tpl-desk">{{ t('dk.w.tpl_desk_only') }}</div>
              <button class="btn block" :disabled="busy" data-testid="ck-stock-done" @click="done(sheet)">{{ t('dk.w.stock_done') }}</button>
              <button v-if="sheet.method === 'template'" class="btn block" :disabled="busy" data-testid="ck-stock-none" @click="done(sheet, '', { none: true })">{{ t('dk.w.none_today') }}</button>
            </template>
            <button v-else class="btn primary block big" :disabled="busy" data-testid="ck-done" @click="done(sheet)">{{ t('dk.w.finish') }}</button>
            <template v-if="sheet.skippable">
              <button v-if="!skipping" class="btn link small" data-testid="ck-skip" @click="skipping = true">{{ t('dk.w.skip') }}</button>
              <div v-else class="ckskip" data-testid="ck-skip-box">
                <span class="small muted">{{ t('dk.w.skip_why') }}</span>
                <div class="fixes"><button v-for="(r, i) in sheet.skip_reasons" :key="i" :data-reason="i" :disabled="busy" @click="skip(sheet, i)">{{ r }}</button></div>
                <div class="row gap"><input v-model="skipText" maxlength="100" :placeholder="t('dk.w.skip_ph')" data-testid="ck-skip-text" />
                  <button class="btn" :disabled="busy || !skipText.trim()" @click="skip(sheet, null)">{{ t('dk.w.skip_ok') }}</button></div>
              </div>
            </template>
          </template>
          <div v-else-if="sheet.done_at || sheet.status === 'skipped'" class="small muted">{{ markSub(sheet) }}</div>
          <div v-if="sheet.review === 'ok'" class="small okc">✓ {{ t('dk.looked_ok', { who: sheet.review_by }) }}</div>
          <p v-if="sheet.method === 'photo'" class="small muted">{{ t(sheet.album ? 'dk.w.photo_foot_album' : 'dk.w.photo_foot') }}</p>
        </div>
      </div>
    </div>
    <CkReview v-if="looking" :key="looking.mark.id" :mark="looking.mark" :run="looking.run" :tz="tz" :branch="bid" :manage="manage"
      @close="looking = null" @changed="looked" />
  </div>
</template>

<style scoped>
.ckscan { background: #f6f1ea; border-radius: 10px; padding: 10px 12px; color: #5b4636; }
.scanbox { display: grid; gap: 8px; }
.scanbox video { width: 100%; max-height: 50vh; border-radius: 10px; background: #000; object-fit: cover; }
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
.ckw-head { display: grid; gap: 2px; background: #fff; border-bottom: 1px solid var(--line); padding: 10px 16px; }
.back { border: 0; background: none; color: var(--ink); font-size: 17px; font-weight: 700; padding: 0; cursor: pointer; text-align: start; }
.ckmarks { padding: 0; overflow: hidden; }
.ckmark { display: grid; grid-template-columns: 46px 34px minmax(0, 1fr) auto; gap: 8px; align-items: center; padding: 8px 12px; border-bottom: 1px solid var(--line); }
.ckmark .tm { padding-top: 0; } .ckmark .tm.none { color: #c9b8a4; font-weight: 400; }
.ckmark.soon { background: #fff4ec; box-shadow: inset 3px 0 0 var(--brand); } .ckmark.late { background: #fdecea; box-shadow: inset 3px 0 0 var(--bad); }
.circle { width: 30px; height: 30px; border-radius: 50%; border: 2px solid #c9b8a4; background: #fff; color: #fff; font-weight: 800; cursor: pointer; display: grid; place-items: center; padding: 0; }
.circle.bad { border-color: var(--bad); } .ckmark.returned .circle { color: var(--bad); font-size: 16px; }
.circle.abn { background: #e0a43a; border-color: #e0a43a; } .dot.abn { background: #e0a43a; }
.circle.plain { color: #8a7563; } .ckmark.skipped .nm b { color: #8a7563; }
.nm { border: 0; background: none; text-align: start; font: inherit; display: grid; gap: 2px; cursor: pointer; padding: 0; min-width: 0; }
.nm small { color: var(--muted); }
.go { border-color: var(--brand); color: var(--brand-dark); }
.center { text-align: center; }
.note { white-space: pre-wrap; margin: 0; }
.howbtn { display: flex; align-items: center; gap: 10px; width: 100%; text-align: start; padding: 10px 12px; border: 1px solid #ead9c4; border-radius: 10px; background: #fbf6ee; color: inherit; font: inherit; cursor: pointer; }
.howbtn .grow { flex: 1; min-width: 0; display: grid; }
.howbtn small { color: #8a7560; overflow-wrap: anywhere; }
.hw { font-size: 12px; margin-inline-start: 4px; }
.stack0 { display: grid; gap: 6px; }
.ph { display: flex; gap: 8px; flex-wrap: wrap; }
.ph img { width: 110px; height: 110px; object-fit: cover; border-radius: 10px; background: #f3ebdf; }
.pp { position: relative; } .pp button { position: absolute; top: -6px; inset-inline-end: -6px; width: 24px; height: 24px; border-radius: 50%; border: 0; background: #2f1810; color: #fff; cursor: pointer; }
label.btn { text-align: center; cursor: pointer; } label.btn.disabled { opacity: .5; pointer-events: none; }
.seg2 { display: grid; grid-template-columns: 1fr 1fr; background: #efe7dc; border-radius: 10px; padding: 3px; }
.seg2 button { border: 0; background: none; padding: 7px; border-radius: 8px; font: inherit; color: #6f5a4b; cursor: pointer; }
.seg2 button.on { background: #fff; color: var(--brand-dark); font-weight: 700; box-shadow: 0 1px 2px rgba(0,0,0,.08); }
.chips2 { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.ckatt { display: grid; gap: 6px; } .ckatt.late { border-inline-start: 4px solid var(--bad); } .ckatt.abnormal { border-inline-start: 4px solid #e0a43a; }
.ckatt.missed { border-inline-start: 4px solid #7a1f16; }
.ckwall2 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.ckph2 { border: 0; padding: 0; background: none; cursor: pointer; position: relative; }
.ckph2 img { width: 100%; aspect-ratio: 1; object-fit: cover; border-radius: 10px; background: #f3ebdf; display: block; }
.ckph2 span { position: absolute; inset-inline-start: 6px; bottom: 6px; font-size: 11px; color: #fff; text-shadow: 0 1px 2px #000; }
.ckret { display: flex; justify-content: space-between; gap: 8px; width: 100%; border: 1px solid #efb4ab; background: #fdecea; color: #b42318; border-radius: 12px;
  padding: 10px 14px; font: inherit; font-weight: 600; cursor: pointer; text-align: start; }
.ckback { display: grid; gap: 6px; border: 1px solid #efb4ab; background: #fdecea; color: #b42318; border-radius: 10px; padding: 10px; }
.ph.sm img { width: 72px; height: 72px; }
.numrow { display: flex; align-items: center; gap: 8px; }
.numrow input { flex: 1; font-size: 24px; font-weight: 700; padding: 10px 12px; text-align: center; }
.numrow input.out { border-color: var(--bad); color: var(--bad); background: #fdecea; }
.numrow .unit { font-size: 18px; font-weight: 700; color: #6f5a4b; }
.okrow { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.okrow button { padding: 14px; border-radius: 12px; border: 2px solid var(--line); background: #fff; font: inherit; font-size: 16px; font-weight: 700; cursor: pointer; }
.okrow .okb.on { border-color: var(--ok); background: #e6f2e2; color: #2f7a2a; } .okrow .abb.on { border-color: #e0a43a; background: #fdf0d5; color: #a15c07; }
.ckabn { display: grid; gap: 8px; border: 1px solid #e7c27a; background: #fff8e6; border-radius: 12px; padding: 12px; color: #6b3f05; }
.fixes { display: flex; flex-wrap: wrap; gap: 6px; }
.fixes button { padding: 7px 12px; border-radius: 999px; border: 1px solid #e6d9c7; background: #fff; font: inherit; cursor: pointer; }
.fixes button.on { border-color: var(--brand); background: var(--brand-soft); color: var(--brand-dark); font-weight: 700; }
.ckskip { display: grid; gap: 8px; border-top: 1px dashed var(--line); padding-top: 10px; }
.ckskip input { flex: 1; } .gap { gap: 8px; }
.abnt { color: #a15c07; } .okc { color: #2f7a2a; }
.deskqr { display: grid; justify-items: center; gap: 8px; padding: 10px; border: 1px dashed var(--line); border-radius: 12px; text-align: center; }
.deskqr img { width: 180px; height: 180px; }
</style>
