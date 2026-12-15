<script setup lang="ts">
// One checklist (docs/CHECKLIST_DESIGN.md §5, mockup 03, 04): when, who, how
// they are reminded on the left; the items, each with its own clock time
// and its way of proving it, in the middle; what the phone shows on the right.
import { computed, onBeforeUnmount, onMounted, reactive, ref, shallowRef, toRaw, watch } from 'vue'
import { blob, del, get, post, put } from '../../api'
import { sendFile } from '../../directUpload'
import { t } from '../../i18n'
import { shrink } from '../../photo'
import { session } from '../../session'
import QRCode from 'qrcode'
import { blankItem, CK_TPL_KINDS, ckError, hhmmToMin, minToHHMM, rangeText, retryPhoto, scanURL, whenText, type Checklist, type CkItem, type CkManualRef, type CkMethod, type CkPage, type CkTarget } from '../../checklist'
import { readTimes } from '../../clockTimes'
import LangsButton from '../LangsButton.vue'
import './strings'
import './strings2'
import './strings3'

// tpl: the platform's template editor (§16): no store, no person, no
// reference photos; what is written goes back to the page as it is
const props = defineProps<{ list: Checklist; page: CkPage; tpl?: boolean }>()
const emit = defineEmits<{ close: []; saved: [c: Checklist]; changed: []; submit: [c: Checklist] }>()
const bid = session.branchId ?? 0
const base = `/merchant/branches/${bid}`
const c = reactive<Checklist>(props.list)
const error = ref('')
const busy = ref(false)
const ICONS = ['🌅', '🌙', '🧹', '🚻', '🌡️', '🧊', '🍳', '🥤', '🛵', '📦', '💡', '🔒', '🧾', '🧯', '✅']

// how many times a day: once, at some clock times, every so many minutes
const many = ref<'once' | 'times' | 'every'>(c.times.length ? 'times' : c.every_min ? 'every' : 'once')
const timesText = ref(c.times.join(', '))
watch(many, m => {
  if (m !== 'times') c.times = []
  if (m !== 'every') { c.every_min = 0; c.every_until = '' } else if (!c.every_min) { c.every_min = 120; c.every_until = '21:00' }
  if (m === 'times') { c.start_anchor = 'fixed'; parseTimes() }
})
// a piece not read as a time is shown and stops the saving, never dropped
// without a word (review 5b80f72 F09b-8: "13.00", "0900")
const timesBad = ref<string[]>([])
function parseTimes() {
  const x = readTimes(timesText.value)
  c.times = x.times; timesBad.value = x.bad
}
const offsetBefore = ref(c.start_offset < 0)
const offsetAbs = ref(Math.abs(c.start_offset))
watch([offsetBefore, offsetAbs], () => { c.start_offset = (offsetBefore.value ? -1 : 1) * Math.abs(Number(offsetAbs.value) || 0) })
const monthText = ref(c.monthdays.join(', '))
watch(monthText, v => { c.monthdays = v.split(/[,，、\s]+/).map(Number).filter(n => n >= 1 && n <= 31) })
const toggleWd = (d: number) => { const i = c.weekdays.indexOf(d); i < 0 ? c.weekdays.push(d) : c.weekdays.splice(i, 1) }
const canDueAnchor = computed(() => (c.start_anchor === 'open' || c.start_anchor === 'close') && c.start_offset < 0 && many.value === 'once')
const stores = computed(() => props.page.stores.filter(s => s.manage))
const toggleStore = (id: number) => { const i = c.branches.indexOf(id); i < 0 ? c.branches.push(id) : c.branches.splice(i, 1) }
const allDay = computed(() => stores.value.filter(s => c.branches.includes(s.id) && s.open === s.close))

// who: chips of the targets, and a picker to add one
const targetName = (x: CkTarget) => x.kind === 'user' ? props.page.staff.find(p => p.id === x.user_id)?.name ?? '?'
  : x.kind === 'station' || x.kind === 'custom' ? x.name ?? '' : t('dk.who.' + x.kind)
const targetKey = (x: CkTarget) => `${x.kind}/${x.user_id ?? ''}/${x.name ?? ''}`
const adding = ref('')
const options = computed(() => {
  const o: { key: string; label: string; group: string; target: CkTarget }[] = []
  const push = (group: string, target: CkTarget) => o.push({ key: targetKey(target), label: targetName(target), group, target })
  push('dk.grp.all', { kind: 'all' })
  for (const s of props.page.stations) push('dk.grp.posts', { kind: 'station', name: s })
  push('dk.grp.posts', { kind: 'packing' })
  for (const p of props.page.custom_posts) push('dk.grp.posts', { kind: 'custom', name: p.name })
  push('dk.grp.posts', { kind: 'rider' })
  push('dk.grp.roles', { kind: 'manager' }); push('dk.grp.roles', { kind: 'cashier' })
  for (const p of props.page.staff) if (p.role !== 'owner') push('dk.grp.people', { kind: 'user', user_id: p.id })
  return o.filter(x => !c.targets.some(y => targetKey(y) === x.key))
})
const groups = computed(() => [...new Set(options.value.map(o => o.group))])
watch(adding, k => { const o = options.value.find(x => x.key === k); if (o) c.targets.push({ ...o.target }); adding.value = '' })

// items: an item's own time is minutes after the start; with a clock-time
// start it is shown and typed as a clock time
const fixedOnce = computed(() => c.start_anchor === 'fixed' && many.value === 'once')
const itemClock = (it: CkItem) => it.at_min === null ? '' : minToHHMM(hhmmToMin(c.start_at) + it.at_min)
function setClock(it: CkItem, v: string) { it.at_min = v ? (hhmmToMin(v) - hhmmToMin(c.start_at) + 1440) % 1440 : null }
function setAfter(it: CkItem, v: string) { it.at_min = v === '' ? null : Math.max(0, Math.min(1440, Number(v) || 0)) }
const addItem = () => c.items.push(blankItem())
const METHODS: CkMethod[] = ['tick', 'photo', 'text', 'number', 'okfail', 'scan', 'count', 'receive', 'template']
// the choices of an item, typed in one line: "调低温度、已报修"
const words = (v: string) => [...new Set(v.split(/[,，、;；\n]+/).map(x => x.trim()).filter(Boolean))].slice(0, 6)
function setNum(it: CkItem, end: 'low' | 'high', v: string) { it[end] = v.trim() === '' || isNaN(Number(v)) ? null : Number(v) }
const hasRange = (it: CkItem) => it.low !== null || it.high !== null
const showMore = (it: CkItem) => isOpen(it) || ['photo', 'number', 'okfail', 'scan', 'count', 'receive', 'template'].includes(it.method) || !!it.note || it.skippable || !!it.manual_id
// "怎么做" (§5.4, Q20): a training manual of the merchant's, the whole of it or one step
const manuals = ref<CkManualRef[]>([])
onMounted(async () => {
  if (props.tpl) return
  try { manuals.value = (await get<{ manuals: CkManualRef[] }>(`${base}/checklist-manuals`)).manuals } catch { /* none to choose */ }
})
// a count item's sheet (docs/INVENTORY_DESIGN.md §27.7): its name, as this
// store's sheets are called; another store finds its own of that name
const sheetNames = ref<string[]>([])
const stockOn = ref(true)
// a template item's template (docs/INVENTORY_FORM_DESIGN.md §13.6): by its name, as this store's are called
const tplNames = ref<Record<string, string[]>>({})
onMounted(async () => {
  if (props.tpl) return
  try {
    const [o, s] = await Promise.all([get<{ settings: { enabled: boolean } }>(`${base}/stock`),
      get<{ sheets: { name: string }[] }>(`${base}/stock/count-sheets`)])
    stockOn.value = o.settings.enabled; sheetNames.value = [...new Set(s.sheets.map(x => x.name))]
    const ts = (await get<{ templates: { kind: string; name: string }[] }>(`${base}/stock/templates`)).templates
    const by: Record<string, string[]> = {}
    for (const x of ts) (by[x.kind] ??= []).push(x.name)
    tplNames.value = by
  } catch { /* stock not theirs to see: no names */ }
})
const manualOf = (it: CkItem) => manuals.value.find(m => m.id === it.manual_id) ?? null
function setManual(it: CkItem, v: string) { it.manual_id = v ? Number(v) : null; it.manual_step = null }
// who will see it: a draft or a manual switched off shows to no one; one not for everyone, only to its readers
function howNote(it: CkItem) {
  const m = manualOf(it)
  if (!m) return it.manual_id ? t('dk.how.gone') : ''
  return m.status !== 'published' ? t('dk.how.' + m.status) : !m.see_all ? t('dk.how.some') : ''
}
const move = (i: number, d: number) => { const j = i + d; if (j < 0 || j >= c.items.length) return; const [x] = c.items.splice(i, 1); c.items.splice(j, 0, x) }
const dropItem = (i: number) => c.items.splice(i, 1)
// the item whose "⋯" is open, and each row's key: the item itself, so that
// moving or deleting one keeps the panel on its item (review 5b80f72 F09b-9)
const open = shallowRef<CkItem | null>(null)
const uids = new WeakMap<object, number>()
let lastUid = 0
function uid(it: CkItem) {
  const raw = toRaw(it)
  let n = uids.get(raw)
  if (!n) { n = ++lastUid; uids.set(raw, n) }
  return n
}
const isOpen = (it: CkItem) => !!open.value && toRaw(open.value) === toRaw(it)
// fewer photos than the least is never the most (review 5b80f72 F09b-10)
function setMinPhotos(it: CkItem) { it.max_photos = Math.max(it.max_photos || 1, it.min_photos) }
// a scan item's code, printed and stuck where it is done (§5.4): scanned
// with the phone's camera, it opens the workbench and does the item
async function printScan(items: CkItem[]) {
  const w = window.open('', '_blank')
  if (!w) return
  const cards = await Promise.all(items.filter(it => it.scan_code).map(async it => {
    const img = await QRCode.toDataURL(scanURL(it.scan_code!), { width: 360, margin: 1 })
    const esc = (x: string) => x.replace(/[&<>"]/g, ch => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[ch]!))
    return `<div class="card"><h2>${esc(c.name)}</h2><img src="${img}" alt=""><h1>${esc(it.name)}</h1><p>${esc(t('dk.scan.print_hint'))}</p><code>${it.scan_code}</code></div>`
  }))
  w.document.write(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>${t('dk.scan.print_title')}</title><style>
    body{font-family:system-ui,-apple-system,"PingFang SC","Noto Sans",sans-serif;margin:0;padding:16px;display:flex;flex-wrap:wrap;gap:16px}
    .card{width:300px;border:2px dashed #999;border-radius:12px;padding:16px;text-align:center;page-break-inside:avoid}
    .card img{width:240px;height:240px}.card h1{font-size:22px;margin:6px 0}.card h2{font-size:14px;color:#666;margin:0 0 6px}
    .card p{font-size:13px;color:#444;margin:4px 0}.card code{font-size:16px;letter-spacing:2px}</style></head><body>${cards.join('')}</body></html>`)
  w.document.close()
  setTimeout(() => w.print(), 300)
}
const scanItems = computed(() => c.items.filter(it => it.method === 'scan' && it.scan_code))
function setMethod(it: CkItem, m: CkMethod) { it.method = m; if (m === 'template' && !it.tpl_kind) it.tpl_kind = 'waste'; if (m === 'photo') { it.min_photos ||= 1; it.max_photos = Math.max(it.max_photos || 1, it.min_photos) } if (m === 'number' || m === 'okfail') it.tell_boss = true }
const order = computed(() => c.items.map((it, i) => ({ it, i })).sort((a, b) => (a.it.at_min ?? 9999) - (b.it.at_min ?? 9999) || a.i - b.i))

// reference photos: "this is how done looks"
const refs = ref<Record<number, string>>({})
async function refUrl(id: number) {
  if (refs.value[id] !== undefined) return
  refs.value[id] = ''
  try { refs.value[id] = await blob(`${base}/checklist-refs/${id}`) } catch (e) { if (retryPhoto(e)) delete refs.value[id] /* else gone */ }
}
watch(() => c.items.flatMap(it => it.refs), ids => { for (const id of ids) void refUrl(id) }, { immediate: true })
onBeforeUnmount(() => { for (const u of Object.values(refs.value)) if (u) URL.revokeObjectURL(u) })
async function addRef(it: CkItem, e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  if (!f || it.refs.length >= 3) return
  try { const small = await shrink(f); const r = await sendFile<{ id: number }>(`${base}/checklist-refs`, 'checklist_ref', small); it.refs.push(r.id) } catch (e) { error.value = ckError(e) }
}

const photosNote = computed(() => c.items.filter(it => it.method === 'photo').reduce((n, it) => n + it.min_photos, 0))
async function save() {
  error.value = ''; busy.value = true
  if (many.value === 'times') {
    parseTimes()
    if (timesBad.value.length || !c.times.length) {
      error.value = timesBad.value.length ? t('dk.f.times_bad', { bad: timesBad.value.join(', ') }) : t('dk.f.times_none')
      busy.value = false; return
    }
  }
  const body = { ...c, items: c.items.map(it => ({ ...it, name: it.name.trim() })).filter(it => it.name) }
  if (props.tpl) { emit('submit', body); busy.value = false; return }
  try {
    const out = c.id ? await put<Checklist>(`${base}/checklists/${c.id}`, body) : await post<Checklist>(`${base}/checklists`, body)
    emit('saved', out)
  } catch (e) { error.value = ckError(e) }
  busy.value = false
}
async function setOn(on: boolean) {
  try { const out = await post<Checklist>(`${base}/checklists/${c.id}/status`, { on }); c.status = out.status; emit('changed') } catch (e) { error.value = ckError(e) }
}
async function remove() {
  if (!confirm(t('dk.delete_confirm', { name: c.name }))) return
  try { await del(`${base}/checklists/${c.id}`); emit('changed'); emit('close') } catch (e) { error.value = ckError(e) }
}
</script>

<template>
  <div class="ckedit" data-testid="ck-editor">
    <div class="ox-head">
      <div><p class="small muted crumb"><a href="#" @click.prevent="emit('close')">{{ t(tpl ? 'ad.ckt.nav' : 'dk.nav') }}</a> › {{ t(tpl ? 'ad.ckt.edit' : 'dk.tab.lists') }}</p>
        <h1>{{ tpl ? (list.name || t('ad.ckt.new')) : c.id ? t('dk.edit_title', { name: c.name }) : t('dk.new') }} <span v-if="c.id" class="ox-pill" :class="c.status === 'on' ? 'ok' : 'plain'">{{ t(c.status === 'on' ? 'dk.on' : 'dk.off') }}</span></h1></div>
      <div class="ox-acts">
        <button class="btn" @click="emit('close')">{{ t('cancel') }}</button>
        <button v-if="c.id" class="btn" data-act="toggle" @click="setOn(c.status !== 'on')">{{ t(c.status === 'on' ? 'dk.turn_off' : 'dk.turn_on') }}</button>
        <button v-if="c.id" class="btn danger" data-act="delete" @click="remove">{{ t('dk.delete') }}</button>
        <button class="btn primary" :disabled="busy" data-testid="ck-save" @click="save">{{ t('save') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="ck-edit-error">{{ error }}</div>

    <div class="ckcols">
      <section class="ox-panel ckform">
        <slot name="extra" />
        <div class="f"><span class="lb">{{ t('dk.f.name') }}</span>
          <div class="row nm"><select v-model="c.icon" class="ic" :aria-label="t('dk.f.icon')"><option value="">—</option><option v-for="i in ICONS" :key="i" :value="i">{{ i }}</option></select>
            <input v-model="c.name" maxlength="40" :placeholder="t('dk.f.name_ph')" data-testid="ck-name" />
            <LangsButton v-if="c.name && !tpl" small :base="base" :scope="c.id ? `checklist/${c.id}` : null" :name="c.name" /></div></div>

        <div class="f"><span class="lb">{{ t('dk.f.days') }}</span>
          <div class="ox-chips"><button v-for="d in ['daily', 'weekly', 'monthly', 'once']" :key="d" :class="{ on: c.days_kind === d }" :data-days="d"
            @click="c.days_kind = d as Checklist['days_kind']">{{ t('dk.days.' + d) }}</button></div>
          <div v-if="c.days_kind === 'weekly'" class="ox-chips wd"><button v-for="d in [1, 2, 3, 4, 5, 6, 0]" :key="d" :class="{ on: c.weekdays.includes(d) }" @click="toggleWd(d)">{{ t('dk.wd.' + d) }}</button></div>
          <input v-if="c.days_kind === 'monthly'" v-model="monthText" :placeholder="t('dk.f.monthdays_ph')" />
          <input v-if="c.days_kind === 'once'" v-model="c.once_day" type="date" /></div>

        <div class="f"><span class="lb">{{ t('dk.f.when') }}</span>
          <div class="box">
            <select v-model="c.start_anchor" :disabled="many === 'times'" data-testid="ck-anchor">
              <option v-for="a in ['fixed', 'open', 'close', ...(page.shifts.length ? ['shift_start', 'shift_end'] : [])]" :key="a" :value="a">{{ t('dk.anchor.' + a) }}</option></select>
            <input v-if="c.start_anchor === 'fixed' && many !== 'times'" v-model="c.start_at" type="time" data-testid="ck-start" />
            <template v-if="c.start_anchor === 'shift_start' || c.start_anchor === 'shift_end'">
              <select v-model="c.start_shift"><option value="">{{ t('dk.f.pick_shift') }}</option><option v-for="s in page.shifts" :key="s" :value="s">{{ s }}</option></select></template>
            <div v-if="c.start_anchor !== 'fixed'" class="row gap">
              <select v-model="offsetBefore"><option :value="true">{{ t('dk.f.before') }}</option><option :value="false">{{ t('dk.f.after') }}</option></select>
              <input v-model.number="offsetAbs" type="number" min="0" max="720" class="num" /> <span>{{ t('dk.f.minutes') }}</span></div>
            <p v-if="allDay.length && (c.start_anchor === 'open' || c.start_anchor === 'close')" class="small bad">{{ t('dk.e.CHECKLIST_ALL_DAY', { store: allDay[0].name }) }}</p>
            <div class="row gap"><span>{{ t('dk.f.due') }}</span><input v-model.number="c.due_min" type="number" min="1" max="1440" class="num" data-testid="ck-due" /><span>{{ t('dk.f.due_after') }}</span></div>
            <label v-if="canDueAnchor" class="chk"><input v-model="c.due_anchor" type="checkbox" /> {{ t(c.start_anchor === 'open' ? 'dk.f.due_at_open' : 'dk.f.due_at_close') }}</label>
            <div class="row gap"><span>{{ t('dk.f.close') }}</span><input v-model.number="c.close_min" type="number" min="0" max="1440" class="num" /><span>{{ t('dk.f.close_after') }}</span></div>
            <p class="small muted">{{ whenText(c) }}</p>
          </div></div>

        <div class="f"><span class="lb">{{ t('dk.f.many') }}</span>
          <div class="ox-chips"><button v-for="m in ['once', 'times', 'every']" :key="m" :class="{ on: many === m }" :data-many="m" @click="many = m as typeof many">{{ t('dk.many.' + m) }}</button></div>
          <input v-if="many === 'times'" v-model="timesText" :placeholder="t('dk.f.times_ph')" data-testid="ck-times" @change="parseTimes" />
          <p v-if="many === 'times' && timesBad.length" class="small bad" data-testid="ck-times-bad">{{ t('dk.f.times_bad', { bad: timesBad.join(', ') }) }}</p>
          <div v-if="many === 'every'" class="row gap"><span>{{ t('dk.f.every') }}</span><input v-model.number="c.every_min" type="number" min="15" max="720" class="num" />
            <span>{{ t('dk.f.every_until') }}</span><input v-model="c.every_until" type="time" /></div></div>

        <div class="f"><span class="lb">{{ t('dk.f.grace') }}</span>
          <div class="row gap"><span>{{ t('dk.f.grace_pre') }}</span><input v-model.number="c.grace_min" type="number" min="0" max="240" class="num" /><span>{{ t('dk.f.grace_post') }}</span></div></div>

        <div class="f"><span class="lb">{{ t('dk.f.who') }}</span>
          <div><div class="chips"><span v-for="(x, i) in c.targets" :key="targetKey(x)" class="ox-tag brand tgt" :data-target="targetKey(x)">{{ targetName(x) }}
              <button :aria-label="t('dk.delete')" @click="c.targets.splice(i, 1)">×</button></span></div>
            <select v-model="adding" data-testid="ck-add-target"><option value="">＋ {{ t('dk.f.add_who') }}</option>
              <optgroup v-for="g in groups" :key="g" :label="t(g)"><option v-for="o in options.filter(x => x.group === g)" :key="o.key" :value="o.key">{{ o.label }}</option></optgroup></select>
            <p class="small muted">{{ t(tpl ? 'ad.ckt.who_hint' : 'dk.f.who_hint') }}</p></div></div>

        <div class="f"><span class="lb">{{ t('dk.f.split') }}</span>
          <div class="stack0">
            <label class="chk"><input v-model="c.split" type="radio" value="shared" /> {{ t('dk.split.shared') }} <span class="small muted">{{ t('dk.split.shared_hint') }}</span></label>
            <label class="chk"><input v-model="c.split" type="radio" value="each" data-testid="ck-each" /> {{ t('dk.split.each') }} <span class="small muted">{{ t('dk.split.each_hint') }}</span></label></div></div>

        <div class="f"><span class="lb">{{ t('dk.f.remind') }}</span>
          <div class="stack0">
            <label class="chk"><input v-model="c.remind_start" type="checkbox" /> {{ t('dk.r.start') }}</label>
            <label class="chk"><input v-model="c.remind_at" type="checkbox" /> {{ t('dk.r.at') }}</label>
            <label class="chk"><input type="checkbox" :checked="c.remind_before > 0" @change="c.remind_before = ($event.target as HTMLInputElement).checked ? 10 : 0" />
              {{ t('dk.r.before_pre') }} <input v-model.number="c.remind_before" type="number" min="0" max="240" class="num s" /> {{ t('dk.r.before_post') }}</label>
            <label class="chk"><input v-model="c.remind_late" type="checkbox" /> {{ t('dk.r.late') }}</label>
            <label class="chk"><input type="checkbox" :checked="c.escalate_min > 0" @change="c.escalate_min = ($event.target as HTMLInputElement).checked ? 15 : 0" />
              {{ t('dk.r.escalate_pre') }} <input v-model.number="c.escalate_min" type="number" min="0" max="720" class="num s" /> {{ t('dk.r.escalate_post') }}</label>
            <p class="small muted">{{ t('dk.r.hint') }}</p></div></div>

        <div v-if="stores.length > 1" class="f"><span class="lb">{{ t('dk.f.stores') }}</span>
          <div class="stack0"><label v-for="s in stores" :key="s.id" class="chk"><input type="checkbox" :checked="c.branches.includes(s.id)" @change="toggleStore(s.id)" /> {{ s.name }}</label></div></div>
      </section>

      <section class="ox-panel ckitems">
        <datalist id="ck-sheet-names"><option v-for="n in sheetNames" :key="n" :value="n" /></datalist>
        <datalist v-for="k in CK_TPL_KINDS" :id="'ck-tpl-names-' + k" :key="k"><option v-for="n in tplNames[k] ?? []" :key="n" :value="n" /></datalist>
        <div class="ox-panel-h"><h2>{{ t('dk.f.items') }} <span class="n">{{ t('dk.items_sub', { n: c.items.length, p: photosNote }) }}</span></h2></div>
        <div class="ithead small muted"><span>{{ fixedOnce ? t('dk.f.at') : t('dk.f.at_after') }}</span><span>{{ t('dk.f.item') }} · {{ t('dk.f.method') }}</span></div>
        <div v-for="(it, i) in c.items" :key="uid(it)" class="it" :class="{ on: isOpen(it) }" :data-item="i">
          <div class="itrow">
            <input v-if="fixedOnce" type="time" :value="itemClock(it)" class="at" :title="t('dk.f.at_hint')" @change="setClock(it, ($event.target as HTMLInputElement).value)" />
            <input v-else type="number" min="0" max="1440" :value="it.at_min ?? ''" class="at" :placeholder="t('dk.f.with_list')" @change="setAfter(it, ($event.target as HTMLInputElement).value)" />
            <div class="meth"><button v-for="m in METHODS" :key="m" :class="[m, { on: it.method === m }]" :title="t('dk.m.' + m)" :data-method="m" @click="setMethod(it, m)">{{ t('dk.m.' + m) }}</button></div>
            <input v-model="it.name" maxlength="60" :placeholder="t('dk.f.item_ph')" :data-testid="'ck-item-' + i" />
            <span class="ops"><button :aria-label="t('dk.up')" @click="move(i, -1)">↑</button><button :aria-label="t('dk.down')" @click="move(i, 1)">↓</button>
              <button :aria-label="t('dk.more')" :class="{ on: isOpen(it) }" @click="open = isOpen(it) ? null : it">⋯</button>
              <button :aria-label="t('dk.delete')" @click="dropItem(i)">×</button></span>
          </div>
          <div v-if="showMore(it)" class="itmore">
            <textarea v-if="isOpen(it) || it.note" v-model="it.note" rows="2" maxlength="300" :placeholder="t('dk.f.note_ph')"></textarea>
            <div v-if="it.method === 'photo'" class="row gap wrap small">
              <span>{{ t('dk.f.photos') }}</span>
              <select v-model.number="it.min_photos" @change="setMinPhotos(it)"><option v-for="n in [1, 2, 3]" :key="n" :value="n">{{ n }}</option></select>–
              <select v-model.number="it.max_photos"><option v-for="n in [1, 2, 3].filter(n => n >= it.min_photos)" :key="n" :value="n">{{ n }}</option></select>
              <label class="chk"><input v-model="it.album" type="checkbox" /> {{ t('dk.album_ok') }}</label>
              <label class="chk"><input v-model="it.selfie" type="checkbox" /> {{ t('dk.f.selfie') }}</label>
            </div>
            <div v-if="it.method === 'scan'" class="row gap wrap small" data-testid="ck-scan">
              <template v-if="it.scan_code"><span>{{ t('dk.scan.code_is') }} <code class="scode">{{ it.scan_code }}</code></span>
                <button class="btn small" data-act="print-scan" @click="printScan([it])">{{ t('dk.scan.print') }}</button></template>
              <span v-else-if="!tpl" class="muted">{{ t('dk.scan.after_save') }}</span>
              <span class="muted">{{ t('dk.scan.hint') }}</span>
            </div>
            <div v-if="it.method === 'count' || it.method === 'receive'" class="stack1 small" data-testid="ck-stock">
              <label v-if="it.method === 'count'" class="row gap wrap"><span>{{ t('dk.stock.sheet') }}</span>
                <input v-model="it.count_sheet" maxlength="40" list="ck-sheet-names" :placeholder="t('dk.stock.sheet_ph')" data-f="count-sheet" /></label>
              <span class="muted">{{ t(it.method === 'count' ? 'dk.stock.count_hint' : 'dk.stock.receive_hint') }}</span>
              <span class="muted">{{ t('dk.stock.need_daily') }}</span>
              <span v-if="!stockOn || tpl" class="muted">{{ t('dk.stock.off_hint') }}</span>
            </div>
            <div v-if="it.method === 'template'" class="stack1 small" data-testid="ck-tpl">
              <label class="row gap wrap"><span>{{ t('dk.stock.tpl_kind') }}</span>
                <select v-model="it.tpl_kind" data-f="tpl-kind"><option v-for="k in CK_TPL_KINDS" :key="k" :value="k">{{ t('dk.stock.tk.' + k) }}</option></select>
                <span>{{ t('dk.stock.tpl_name') }}</span>
                <input v-model="it.tpl_name" maxlength="40" :list="'ck-tpl-names-' + it.tpl_kind" :placeholder="t('dk.stock.tpl_name_ph')" data-f="tpl-name" /></label>
              <span class="muted">{{ t('dk.stock.tpl_hint') }}</span>
              <span v-if="it.tpl_kind === 'transfer'" class="muted">{{ t('dk.stock.tpl_desk') }}</span>
              <span class="muted">{{ t('dk.stock.need_daily') }}</span>
              <span v-if="!stockOn || tpl" class="muted">{{ t('dk.stock.off_hint') }}</span>
            </div>
            <div v-if="it.method === 'number'" class="row gap wrap small" data-testid="ck-range">
              <span>{{ t('dk.f.unit') }}</span><input v-model="it.unit" maxlength="10" class="num s" placeholder="°C" data-f="unit" />
              <span>{{ t('dk.f.range') }}</span>
              <input type="number" step="any" class="num" :value="it.low ?? ''" :placeholder="t('dk.f.low')" data-f="low" @change="setNum(it, 'low', ($event.target as HTMLInputElement).value)" />–
              <input type="number" step="any" class="num" :value="it.high ?? ''" :placeholder="t('dk.f.high')" data-f="high" @change="setNum(it, 'high', ($event.target as HTMLInputElement).value)" />
              <span v-if="hasRange(it)" class="muted">{{ t('dk.f.range_is', { r: rangeText(it.low, it.high, it.unit) }) }}</span>
            </div>
            <template v-if="it.method === 'okfail' || (it.method === 'number' && hasRange(it))">
              <label class="stack1 small"><span>{{ t(it.method === 'number' ? 'dk.f.fixes_num' : 'dk.f.fixes_ok') }}</span>
                <input :value="it.fixes.join('、')" maxlength="200" :placeholder="t('dk.f.fixes_ph')" data-f="fixes" @change="it.fixes = words(($event.target as HTMLInputElement).value)" /></label>
              <div class="row gap wrap small">
                <label v-if="it.method === 'number'" class="chk"><input type="checkbox" :checked="it.retest_min > 0" data-f="retest" @change="it.retest_min = ($event.target as HTMLInputElement).checked ? 30 : 0" />
                  {{ t('dk.f.retest_pre') }} <input v-model.number="it.retest_min" type="number" min="0" max="240" class="num s" /> {{ t('dk.f.retest_post') }}</label>
                <label class="chk"><input v-model="it.tell_boss" type="checkbox" data-f="tell" /> {{ t('dk.f.tell_boss') }}</label>
              </div>
            </template>
            <div v-if="isOpen(it) || it.skippable" class="row gap wrap small">
              <label class="chk"><input v-model="it.skippable" type="checkbox" data-f="skippable" /> {{ t('dk.f.skippable') }}</label>
              <input v-if="it.skippable" :value="it.skip_reasons.join('、')" maxlength="200" class="grow" :placeholder="t('dk.f.skips_ph')" data-f="skips"
                @change="it.skip_reasons = words(($event.target as HTMLInputElement).value)" />
            </div>
            <div v-if="!tpl && (isOpen(it) || it.manual_id)" class="row gap wrap small" data-testid="ck-how">
              <span>📖 {{ t('dk.how') }}</span>
              <select :value="it.manual_id ?? ''" data-f="manual" @change="setManual(it, ($event.target as HTMLSelectElement).value)">
                <option value="">{{ t('dk.how.none') }}</option>
                <option v-if="it.manual_id && !manualOf(it)" :value="it.manual_id">{{ t('dk.how.gone') }}</option>
                <option v-for="m in manuals" :key="m.id" :value="m.id">{{ m.title }}</option>
              </select>
              <select v-if="manualOf(it)?.steps.length" :value="it.manual_step ?? ''" data-f="manual-step"
                @change="it.manual_step = Number(($event.target as HTMLSelectElement).value) || null">
                <option value="">{{ t('dk.how.whole') }}</option>
                <option v-for="(st, k) in manualOf(it)!.steps" :key="st.id" :value="st.id">{{ t('dk.how.step', { n: k + 1, t: st.title }) }}</option>
              </select>
              <span v-if="howNote(it)" class="muted" data-f="how-note">{{ howNote(it) }}</span>
              <span v-else-if="!it.manual_id" class="muted">{{ manuals.length ? t('dk.how.hint') : t('dk.how.no_manuals') }}</span>
            </div>
            <div v-if="!tpl && (isOpen(it) || it.refs.length)" class="refs">
              <span class="small muted">{{ t('dk.f.refs') }}</span>
              <span v-for="(r, k) in it.refs" :key="r" class="ref"><img :src="refs[r] || undefined" alt="" /><button :aria-label="t('dk.delete')" @click="it.refs.splice(k, 1)">×</button></span>
              <label v-if="it.refs.length < 3" class="btn small addref">＋<input type="file" accept="image/*" hidden @change="addRef(it, $event)" /></label>
            </div>
          </div>
        </div>
        <button class="btn block addit" data-testid="ck-add-item" @click="addItem">＋ {{ t('dk.f.add_item') }}</button>
        <button v-if="scanItems.length > 1" class="btn block" @click="printScan(scanItems)">{{ t('dk.scan.print_all', { n: scanItems.length }) }}</button>
        <div class="ox-tip small">{{ t('dk.f.items_tip', { grace: c.grace_min }) }}</div>
      </section>

      <section class="ox-panel ckprev">
        <div class="ox-panel-h"><h2>{{ t('dk.preview') }}</h2><span class="small muted">{{ t('dk.preview_sub') }}</span></div>
        <div class="phonebox">
          <div class="pb-top"><b>{{ c.icon }} {{ c.name || t('dk.f.name_ph') }}</b><span>0/{{ c.items.filter(x => x.name).length }}</span></div>
          <div v-for="{ it, i } in order" v-show="it.name" :key="i" class="pb-it">
            <span class="tm">{{ it.at_min === null ? '—' : fixedOnce ? itemClock(it) : '+' + it.at_min }}</span><i></i>
            <span class="grow">{{ it.name }}<small v-if="it.method !== 'tick'">{{ it.method === 'photo' ? t('dk.photos_n', { n: it.min_photos })
              : it.method === 'number' && hasRange(it) ? t('dk.f.range_is', { r: rangeText(it.low, it.high, it.unit) }) : t('dk.m.' + it.method) }}</small></span>
            <span v-if="it.method !== 'tick'" class="act">{{ it.method === 'photo' ? t('dk.w.shoot') : it.method === 'text' ? t('dk.w.write') : it.method === 'number' ? t('dk.w.fill') : it.method === 'scan' ? t('dk.m.scan') : t('dk.w.answer') }}</span>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.ckedit { display: grid; gap: 14px; }
.crumb { margin: 0 0 2px; } .crumb a { color: inherit; }
.ckcols { display: grid; grid-template-columns: minmax(350px, 1fr) minmax(0, 1.3fr) 260px; gap: 14px; align-items: start; }
@media (max-width: 1280px) { .ckcols { grid-template-columns: minmax(300px, 1fr) minmax(0, 1.4fr); } .ckprev { display: none; } }
@media (max-width: 900px) { .ckcols { grid-template-columns: minmax(0, 1fr); } }
.f { display: grid; grid-template-columns: 80px minmax(0, 1fr); gap: 8px 12px; padding: 10px 0; border-bottom: 1px solid #f3ebdf; align-items: start; }
.f > *:not(.lb) { grid-column: 2; }
.lb { color: #6f5a4b; padding-top: 6px; font-size: 14px; }
.nm { gap: 6px; } .nm input { flex: 1; min-width: 0; } .ic { width: 64px; }
.box { display: grid; gap: 8px; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 10px; }
.row.gap { gap: 6px; align-items: center; flex-wrap: wrap; } .row.gap > span:first-child { white-space: nowrap; } .wrap { flex-wrap: wrap; }
.itmore .row select { width: auto; }
.num { width: 88px; } .num.s { width: 64px; display: inline-block; padding: 4px 6px; }
.chk { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.stack0 { display: grid; gap: 6px; }
.chips { display: flex; flex-wrap: wrap; gap: 4px; margin-bottom: 6px; }
.tgt button { border: 0; background: none; color: inherit; cursor: pointer; padding: 0 0 0 4px; font-weight: 700; }
.wd { margin-top: 6px; }
.bad { color: var(--bad); }
.ithead { display: grid; grid-template-columns: 116px minmax(0, 1fr); gap: 8px; padding: 0 4px 6px; }
.it { border-bottom: 1px solid #f3ebdf; padding: 8px 4px; } .it.on { background: #fdf8f1; }
/* the time, the name and its buttons on a line; the ways of proving it under the name */
.itrow { display: grid; grid-template-columns: 116px minmax(0, 1fr) auto; grid-template-areas: "at name ops" ". meth meth"; gap: 6px 8px; align-items: center; }
.itrow > .at { grid-area: at; } .itrow > .meth { grid-area: meth; } .itrow > .ops { grid-area: ops; }
.itrow > input:not(.at) { grid-area: name; min-width: 0; }
.at { width: 116px; }
.meth { display: flex; flex-wrap: wrap; justify-self: start; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: var(--line); gap: 1px; }
.meth button { flex: 0 0 auto; border: 0; background: #fff; font: inherit; font-size: 12.5px; padding: 5px 6px; cursor: pointer; color: #6f5a4b; white-space: nowrap; }
.meth button.on.tick { background: #e6f2e2; color: #2f7a2a; font-weight: 700; } .meth button.on.photo { background: #fbe3df; color: #b42318; font-weight: 700; }
.meth button.on.text { background: #efe9e1; color: #5b4636; font-weight: 700; }
.meth button.on.number { background: #e4ecf8; color: #2556a8; font-weight: 700; } .meth button.on.okfail { background: #fdf0d5; color: #a15c07; font-weight: 700; }
.meth button.on.scan { background: #e9e4f6; color: #5b3fa8; font-weight: 700; }
.meth button.on.count, .meth button.on.receive { background: #e2f1f0; color: #1d6b64; font-weight: 700; }
.scode { font-size: 13px; letter-spacing: 1px; background: #f6f1ea; padding: 1px 6px; border-radius: 4px; }
.stack1 { display: grid; gap: 4px; } .grow { flex: 1; min-width: 160px; }
.ops { display: inline-flex; gap: 2px; } .ops button { border: 0; background: none; cursor: pointer; color: #8a7464; font-size: 15px; padding: 2px 5px; } .ops button.on { color: var(--brand); }
.itmore { display: grid; gap: 8px; padding: 8px 0 0; padding-inline-start: 124px; }
@media (max-width: 700px) { .itrow { grid-template-columns: 80px minmax(0, 1fr) auto; grid-template-areas: "at name ops" "meth meth meth"; } .at { width: 80px; } .itmore { padding-inline-start: 0; } .ithead { display: none; } }
.refs { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.ref { position: relative; } .ref img { width: 56px; height: 56px; object-fit: cover; border-radius: 8px; background: #f3ebdf; display: block; }
.ref button { position: absolute; top: -6px; inset-inline-end: -6px; border: 0; border-radius: 50%; width: 20px; height: 20px; background: #2f1810; color: #fff; cursor: pointer; line-height: 1; }
.addref { cursor: pointer; }
.addit { margin: 10px 0; border-style: dashed; }
.phonebox { border: 8px solid #2f1810; border-radius: 26px; padding: 10px; background: #fff; display: grid; gap: 4px; }
.pb-top { display: flex; justify-content: space-between; padding: 4px 2px 8px; border-bottom: 1px solid var(--line); }
.pb-it { display: flex; gap: 8px; align-items: center; padding: 7px 2px; border-bottom: 1px solid #f3ebdf; font-size: 13.5px; }
.pb-it .tm { width: 42px; font-weight: 700; font-variant-numeric: tabular-nums; font-size: 12.5px; }
.pb-it i { width: 16px; height: 16px; border-radius: 50%; border: 1.5px solid #c9b8a4; flex: none; }
.pb-it .grow { flex: 1; min-width: 0; display: grid; } .pb-it small { color: var(--muted); font-size: 11.5px; }
.pb-it .act { border: 1px solid var(--line); border-radius: 8px; padding: 2px 8px; font-size: 12px; }
</style>
