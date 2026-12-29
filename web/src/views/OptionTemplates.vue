<script setup lang="ts">
// The items page's "选项模板" tab (docs/OPTION_TEMPLATE_DESIGN.md §4.5): the
// store's templates, the item note pinned on top and the rest by where they
// started (选规格 / 加东西 / 选口味); the chosen one with its name, the title
// customers see, its rules, its choices and the items that use it; and a live
// picture of what customers see. The store's page (merchantLayout) shows one
// list, and a template opens in a window over it; the head office's and the
// platform's show the three side by side, the first one open. A priced
// template is an option group of every item using it, kept in step; a free
// one is tags; a note for the whole order (整单备注) is tags offered at
// checkout, in the ways of ordering ticked. The platform back office uses it
// too, with its own `base`, and so does the head office (base /hq/:mid,
// docs/CHAIN_DESIGN.md §7.6): there choices are never sold out (that is each
// store's) and there are no ready-made templates, notes for the whole order or
// translations. A store's copy of a head office template is locked but for
// choices sold out.
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, del, get, post, put } from '../api'
import { currencySymbol, money, t, toMajor, toMinor } from '../i18n'
import { imeKey } from '../ime'
import LangsButton from './LangsButton.vue'
import '../optionTemplates'
import { lineOf, minsText, modesOf, NOTE_MODES, PURPOSES, startRules } from '../optionTemplates'
import { rule } from '../notes'
import '../menuPage'
import MxIcon from './MxIcon.vue'
import TemplateStock from './stock/TemplateStock.vue'
import '../hqMenu'
import '../hqItems'
import '../stock'
import { can } from '../session'
import type { Category, Item, OptionTemplate, OrderNoteMode, StarterSet, StarterTemplate, TemplatePurpose } from '../types'

const props = defineProps<{ base: string; cats: Category[]; canEdit: boolean; cur: string; merchantLayout?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const isHQ = /^\/hq\/\d+$/.test(props.base)
// what the choices take from stock: the store's, or the head office's for its goods (§7.7)
const stockBase = isHQ || /^\/merchant\/branches\/\d+$/.test(props.base) && (can('menu.edit') || can('inventory.manage'))
// what a new template starts from: the head office's are on goods only
const starts = isHQ ? PURPOSES.filter(p => p === 'spec' || p === 'addon' || p === 'flavor') : PURPOSES

const ICONS = ['🧋', '☕', '🍟', '🍜', '🍚', '🥩', '🥬', '🌶️', '🧊', '🧂', '🥢', '🍰', '🥤', '💆', '⏱️', '➕', '📝', '⭐']

interface Row { id: number; code: string; name: string; name_en: string; price: number | string | null; sold_out: boolean; off: boolean
  mins: number | string | null; preset: boolean }
interface Form { id: number; purpose: TemplatePurpose; name: string; title: string; title_en: string; icon: string; min_select: number; max_select: number
  allow_qty: boolean; priced: boolean; max_chars: number; placeholder: string; timed: boolean; modes: OrderNoteMode[]; rows: Row[] }

const list = ref<OptionTemplate[]>([])
const loaded = ref(false)
const error = ref('')
const notice = ref('')
const sel = ref(0)
const startModes = (p: TemplatePurpose): OrderNoteMode[] => p === 'order_note' ? ['delivery', 'pickup', 'dine_in', 'manual'] : []
const blankForm = (p: TemplatePurpose = 'flavor'): Form => ({ id: 0, purpose: p, name: '', title: '', title_en: '', icon: '', ...startRules(p), max_chars: 50,
  placeholder: '', timed: false, modes: startModes(p), rows: [] })
const form = reactive<Form>(blankForm())
const dirty = ref(false)
const busy = ref(false)
const blankRow = (): Row => ({ id: 0, code: '', name: '', name_en: '', price: null, sold_out: false, off: false, mins: null, preset: false })
const isNote = computed(() => form.purpose === 'item_note')
// the store's copy of a head office template: only sold out changes here
const locked = computed(() => !isHQ && !!list.value.find(x => x.id === form.id)?.hq)
const editable = computed(() => props.canEdit && !locked.value)
// a note for the whole order: free tags, never required, offered by way of ordering
const isOrder = computed(() => form.purpose === 'order_note')
// choices may cost, add minutes, be picked to start with
const priced = computed(() => form.priced && !isNote.value && !isOrder.value)
const canTime = computed(() => form.purpose === 'spec' || form.purpose === 'addon')

// repick false: the list only, the form being written is left as it is
// (review 5b80f72 F04-9)
async function load(keep = sel.value, repick = true) {
  try {
    list.value = (await get<{ templates: OptionTemplate[] }>(`${props.base}/option-templates`)).templates
    loaded.value = true
    // with no template to keep, the store's page shows its list alone
    const first = props.merchantLayout ? 0 : list.value.find(x => x.purpose !== 'item_note')?.id ?? list.value[0]?.id ?? 0
    if (repick) pick(list.value.some(x => x.id === keep) ? keep : first)
  } catch (e) { error.value = (e as Error).message }
}
onMounted(() => load())

function pick(id: number) {
  sel.value = id
  const x = list.value.find(x => x.id === id)
  if (!x) Object.assign(form, blankForm())
  else Object.assign(form, { id: x.id, purpose: x.purpose, name: x.name, title: x.title, title_en: x.title_en, icon: x.icon, min_select: x.min_select,
    max_select: x.max_select, allow_qty: x.allow_qty, priced: x.priced, max_chars: x.max_chars, placeholder: x.placeholder,
    timed: !!x.timed, modes: [...(x.modes ?? [])],
    rows: x.items.map(i => ({ id: i.id, code: i.code, name: i.name, name_en: i.name_en, price: x.priced ? toMajor(i.price).toFixed(2) : null, sold_out: i.sold_out, off: !i.active,
      mins: i.extra_min || null, preset: !!i.preset })) })
  error.value = ''
  resetPreview()
  void nextTick(() => { dirty.value = false })
}
watch(form, () => { dirty.value = true }, { deep: true })

function choose(id: number) {
  if (dirty.value && sel.value !== id && !confirm(t('tp.unsaved'))) return
  notice.value = ''
  pick(id)
}
// ---- the store's page: the window over the list ----
const win = ref<HTMLElement>()
let opener: Element | null = null
function closeWin() {
  // a new template with nothing written yet has nothing to lose
  const written = form.id ? dirty.value : !!(form.name.trim() || form.title.trim() || filled.value.length)
  if (busy.value || written && !confirm(t('tp.unsaved'))) return
  notice.value = ''
  pick(0)
}
// the key press goes to what lies on top: the items to pick, or the languages (still on their button)
function escWin(e: KeyboardEvent) {
  if (imeKey(e) || (e.target as Element).closest('.langs-btn')) return
  if (apply.open) apply.open = false
  else closeWin()
}
watch(sel, (now, was) => {
  if (!props.merchantLayout) return
  if (!was) opener = document.activeElement
  void nextTick(() => {
    if (!now) (opener as HTMLElement | null)?.focus?.()
    else if (!win.value?.contains(document.activeElement)) win.value?.focus()
  })
})
function newTemplate(p: TemplatePurpose = 'flavor') {
  if (dirty.value && sel.value !== -1 && !confirm(t('tp.unsaved'))) return
  sel.value = -1
  Object.assign(form, { ...blankForm(p), rows: [blankRow(), blankRow()] })
  error.value = ''; notice.value = ''
  resetPreview()
  void nextTick(() => document.querySelector<HTMLInputElement>('[data-testid="ot-name"]')?.focus())
}
// a new template's starting point sets its rules; they can be changed after
function startFrom(p: TemplatePurpose) {
  Object.assign(form, { purpose: p, ...startRules(p), modes: startModes(p), timed: form.timed && (p === 'spec' || p === 'addon') })
  resetPreview()
}
function toggleMode(m: OrderNoteMode) { form.modes = form.modes.includes(m) ? form.modes.filter(x => x !== m) : NOTE_MODES.filter(x => x === m || form.modes.includes(x)) }
// one choice picked to start with when customers pick one
function setPreset(i: number) { if (form.max_select === 1 && form.rows[i].preset) form.rows.forEach((r, j) => { if (j !== i) r.preset = false }) }
function addRow() {
  form.rows.push(blankRow())
  void nextTick(() => { const all = document.querySelectorAll<HTMLInputElement>('[data-testid="ot-row-name"]'); all[all.length - 1]?.focus() })
}
function enterRow(i: number) { if (i === form.rows.length - 1) addRow() }
function removeRow(i: number) { form.rows.splice(i, 1) }

const tagList = ref<HTMLElement>()
const draggedTag = ref<number | null>(null)
const tagTarget = ref<number | null>(null)
function moveTag(from: number, to: number, focus = false) {
  if (!editable.value || from === to || !form.rows[from] || !form.rows[to]) return
  const [row] = form.rows.splice(from, 1)
  form.rows.splice(to, 0, row)
  if (focus) void nextTick(() => tagList.value?.querySelectorAll<HTMLElement>('.tp-tag-grip')[to]?.focus())
}
function startTagDrag(event: DragEvent, index: number) {
  draggedTag.value = index
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', String(index))
  }
}
function endTagDrag() {
  draggedTag.value = null
  tagTarget.value = null
}
function dropTag(to: number) {
  if (draggedTag.value !== null) moveTag(draggedTag.value, to)
  endTagDrag()
}

const filled = computed(() => form.rows.filter(r => r.name.trim() || r.code.trim()))
const live = computed(() => filled.value.filter(r => !r.off))
const counts = computed(() => Array.from({ length: Math.max(1, live.value.length) }, (_, i) => i + 1))
// the item note first, then the rest by where they started
const sectionsOf = (purposes: TemplatePurpose[]) => {
  const q = search.value.trim().toLowerCase()
  const shown = list.value.filter(x => !q || x.name.toLowerCase().includes(q) || x.title.toLowerCase().includes(q))
  return purposes.map(p => ({ p, list: shown.filter(x => x.purpose === p) })).filter(s => s.list.length)
}
const sections = computed(() => sectionsOf(PURPOSES))
const allSections = computed(() => sectionsOf(['item_note', ...PURPOSES]))
// a row of the store's list shows this many choices, then "+n"
const CHOICES = 8
const choicesOf = (x: OptionTemplate) => x.items.filter(i => i.active)
const note = computed(() => list.value.find(x => x.purpose === 'item_note') ?? null)
const others = computed(() => list.value.filter(x => x.purpose !== 'item_note'))
const search = ref('')
const ruleOf = (x: { min_select: number; max_select: number }) => rule(x.min_select, x.max_select)

function errText(e: unknown) {
  if (e instanceof ApiError) {
    if (e.code === 'TEMPLATE_CODE_TWICE') return t('tp.code_twice', { code: e.details?.code ?? '' })
    if (e.code === 'TEMPLATE_CHOICE_TWICE') return t('ot.choice_twice', { name: e.details?.name ?? '' })
    if (e.code === 'TEMPLATE_NAME_TAKEN') return t('nt.taken')
    if (e.code === 'TEMPLATE_FREE') return t('ot.free_price')
    if (e.code === 'ITEM_TEMPLATES_FULL') return t('ot.full', { names: (e.details?.names ?? []).join('、') })
    if (e.code === 'TEMPLATE_PRESETS') return t('ot.presets_over')
    if (e.code === 'HQ_TEMPLATE') return t('ls.e.HQ_TEMPLATE')
  }
  return (e as Error).message
}

async function save() {
  error.value = ''; notice.value = ''
  if (!isNote.value && (!filled.value.length || filled.value.some(r => !r.name.trim()))) { error.value = t('ot.need_rows'); return }
  busy.value = true
  const n = live.value.length
  const timed = canTime.value && form.timed
  const body = { purpose: form.purpose, name: form.name, title: form.title, title_en: form.title_en, icon: form.icon,
    min_select: isNote.value || isOrder.value ? 0 : Math.min(form.min_select, n), max_select: isNote.value ? 0 : Math.min(form.max_select, n),
    allow_qty: priced.value && form.max_select !== 1 && form.allow_qty, priced: priced.value,
    max_chars: form.max_chars, placeholder: form.placeholder, timed, modes: isOrder.value ? form.modes : [],
    items: filled.value.map(r => ({ id: r.id, code: r.code, name: r.name, name_en: r.name_en, price: priced.value ? toMinor(r.price ?? 0) : 0,
      sold_out: r.sold_out, active: !r.off, extra_min: timed ? Math.max(0, Math.min(600, Math.round(Number(r.mins) || 0))) : 0,
      preset: priced.value && r.preset && !r.off && !r.sold_out })) }
  if (body.max_select && body.max_select < Math.max(body.min_select, 1)) body.max_select = Math.max(body.min_select, 1)
  try {
    const r = form.id ? await put<{ id: number }>(`${props.base}/option-templates/${form.id}`, body)
      : await post<{ id: number }>(`${props.base}/option-templates`, body)
    dirty.value = false
    // the store's window closes on a change; a new template stays open, its items are chosen next
    await load(props.merchantLayout && form.id ? 0 : r.id)
    notice.value = t('tp.saved')
    emit('changed')
  } catch (e) { error.value = errText(e) } finally { busy.value = false }
}

async function remove() {
  const x = list.value.find(x => x.id === form.id)
  if (!x || !confirm(t('ot.delete_confirm', { name: x.name, n: x.item_ids.length }))) return
  try { await del(`${props.base}/option-templates/${x.id}`); dirty.value = false; await load(0); emit('changed') } catch (e) { error.value = errText(e) }
}

// ---- what customers see: pick and see the extra money ----
// Keep the actual draft row selected as its neighbors are moved, paused or deleted.
const pv = ref<Row[] | null>(null)
const pvText = ref('')
const noteMax = computed(() => Math.min(200, Math.max(1, Math.trunc(Number(form.max_chars)) || 50)))
const available = computed(() => live.value.filter(r => !r.sold_out))
const pvMax = computed(() => isNote.value || !form.max_select ? Infinity : form.max_select)
const presetPicks = computed(() => priced.value ? form.rows.filter(r => r.preset) : [])
const pvOn = computed(() => (pv.value ?? presetPicks.value).filter(r => available.value.includes(r)).slice(0, pvMax.value))
const pvSum = computed(() => priced.value ? pvOn.value.reduce((s, r) => s + toMinor(r.price ?? 0), 0) : 0)
const pvMins = computed(() => canTime.value && form.timed ? pvOn.value.reduce((s, r) => s + (Number(r.mins) || 0), 0) : 0)

function resetPreview() {
  pv.value = null
  pvText.value = ''
}
watch(noteMax, max => { pvText.value = [...pvText.value].slice(0, max).join('') })
watch([available, pvMax], () => { if (pv.value !== null) pv.value = pvOn.value })
watch(presetPicks, (next, prev) => {
  if (next.length !== prev.length || next.some(row => !prev.includes(row))) pv.value = null
})

function togglePv(row: Row) {
  if (row.sold_out) return
  const picks = pvOn.value
  if (picks.includes(row)) pv.value = picks.filter(r => r !== row)
  else if (pvMax.value === 1) pv.value = [row]
  else if (picks.length < pvMax.value) pv.value = [...picks, row]
}

// ---- ready-made templates, by industry ----
const starters = reactive<{ open: boolean; list: StarterTemplate[]; sets: StarterSet[]; set: string; chosen: string[]; busy: boolean }>(
  { open: false, list: [], sets: [], set: '', chosen: [], busy: false })
async function openStarters() {
  try {
    const r = await get<{ starters: StarterTemplate[]; sets: StarterSet[]; set: string }>(`${props.base}/option-templates/starters`)
    Object.assign(starters, { list: r.starters, sets: r.sets, chosen: [], open: true })
    pickSet(r.set)
  } catch (e) { error.value = (e as Error).message }
}
// an industry ticks its templates the store does not have yet and shows them first
function pickSet(key: string) {
  starters.set = key
  const set = starters.sets.find(x => x.key === key)
  starters.chosen = set ? set.templates.filter(k => !starters.list.find(s => s.key === k)?.added) : []
}
const curSet = computed(() => starters.sets.find(x => x.key === starters.set) ?? null)
const shownStarters = computed(() => {
  const set = curSet.value
  return set ? set.templates.map(k => starters.list.find(s => s.key === k)).filter(s => !!s) : starters.list
})
async function addStarters() {
  starters.busy = true
  try {
    const r = await post<{ ids: number[] }>(`${props.base}/option-templates/starters`, { keys: starters.chosen, set: starters.set })
    starters.open = false
    await load(props.merchantLayout ? sel.value : r.ids[0] ?? sel.value, !dirty.value)
    emit('changed')
  } catch (e) { error.value = errText(e) } finally { starters.busy = false }
}

// ---- apply to items ----
const apply = reactive<{ open: boolean; ids: number[]; busy: boolean; error: string }>({ open: false, ids: [], busy: false, error: '' })
const current = computed(() => list.value.find(x => x.id === form.id) ?? null)
// a good of the head office takes the head office's templates only: at a
// store it is listed and cannot be ticked (review 5b80f72 B11-6)
const mine = (it: Item) => isHQ || !it.hq
const theirs = computed(() => new Set(props.cats.flatMap(c => c.items).filter(it => !mine(it)).map(it => it.id)))
function startApply() {
  Object.assign(apply, { open: true, ids: (current.value?.item_ids ?? []).filter(id => !theirs.value.has(id)), busy: false, error: '' })
}
function toggleItem(id: number) { const i = apply.ids.indexOf(id); if (i >= 0) apply.ids.splice(i, 1); else apply.ids.push(id) }
function toggleCat(c: Category) {
  const ids = c.items.filter(mine).map(i => i.id)
  const all = ids.every(id => apply.ids.includes(id))
  apply.ids = all ? apply.ids.filter(id => !ids.includes(id)) : [...new Set([...apply.ids, ...ids])]
}
async function saveApply() {
  apply.busy = true; apply.error = ''
  try {
    await put(`${props.base}/option-templates/${form.id}/items`, { item_ids: apply.ids })
    apply.open = false
    await load(form.id, !dirty.value)
    emit('changed')
  } catch (e) { apply.error = errText(e) } finally { apply.busy = false }
}
const allItems = computed(() => props.cats.flatMap(c => c.items))
const linked = computed(() => isNote.value ? allItems.value : (current.value?.item_ids ?? []).map(id => allItems.value.find(i => i.id === id)).filter(i => !!i))
const starterLine = (s: StarterTemplate) => s.items.map(x => x.name + (x.price ? ' +' + m(x.price) : '') + (x.extra_min ? ' ' + minsText(x.extra_min) : '')).join('、')
const m = (minor: number) => money(minor, props.cur)
const sym = computed(() => currencySymbol(props.cur))
const purposeName = (p: TemplatePurpose) => p === 'item_note' ? t('ot.note_pinned') : t('ot.p.' + p)
</script>

<template>
  <div class="tp-page" :class="{ 'merchant-templates': merchantLayout }" data-testid="option-templates">
    <p class="tp-intro">{{ t(isHQ ? 'ls.ot.intro' : 'ot.intro') }}</p>
    <div class="tp-wrap">
      <!-- the store's page: every template in one list -->
      <section v-if="merchantLayout" class="tp-card tp-all" data-testid="ot-list">
        <div class="tp-ah">
          <h2>{{ t('ot.tab') }}</h2><span class="muted">{{ t('mx.n_tpl', { n: list.length }) }}</span>
          <label class="tp-search"><MxIcon name="search" class="si" /><input v-model="search" type="search" :aria-label="t('mx.search_tpl')" :placeholder="t('mx.search_tpl')" data-testid="ot-search" /></label>
          <div v-if="canEdit" class="tp-aa">
            <button data-help="ot-starters" type="button" class="btn" data-testid="ot-starters" @click="openStarters">{{ t('nt.starters') }}</button>
            <button data-help="ot-new" type="button" class="btn primary" data-testid="ot-new" @click="newTemplate()">{{ t('ot.new') }}</button>
          </div>
        </div>
        <template v-if="sel === 0">
          <div v-if="error" class="banner bad small tp-amsg">{{ error }}</div>
          <div v-if="notice" class="banner ok small tp-amsg" role="status" data-testid="ot-notice">{{ notice }}</div>
        </template>
        <template v-for="s in allSections" :key="s.p">
          <h3 class="tp-ag">{{ purposeName(s.p) }}</h3>
          <button v-for="x in s.list" :key="x.id" type="button" class="tp-tr" aria-haspopup="dialog"
            :data-testid="x.purpose === 'item_note' ? 'ot-item-note' : `ot-item-${x.name}`" @click="choose(x.id)">
            <span class="tp-ico" aria-hidden="true">{{ x.icon || (x.purpose === 'item_note' ? '📝' : '➕') }}</span>
            <span class="tp-tn"><b>{{ x.name || x.title }}<em v-if="x.hq" class="tp-hq" data-testid="ot-hq-tag">{{ t('ls.ot.hq') }}</em></b>
              <small v-if="x.name && x.title !== x.name">{{ t('ot.title') }}：{{ x.title }}</small></span>
            <span class="tp-tc">
              <span v-for="i in choicesOf(x).slice(0, CHOICES)" :key="i.id" class="tp-tco" :class="{ out: i.sold_out }">{{ i.name }}<small v-if="x.priced && i.price"> +{{ m(i.price) }}</small><small v-if="i.sold_out"> {{ t('mx.sold_out') }}</small></span>
              <span v-if="choicesOf(x).length > CHOICES" class="tp-tco more">+{{ choicesOf(x).length - CHOICES }}</span></span>
            <span class="tp-tu"><span v-if="x.purpose !== 'item_note'">{{ ruleOf(x) }}</span>
              <small v-if="x.purpose === 'order_note'">{{ modesOf(x) }}</small>
              <small v-else-if="x.purpose !== 'item_note'">{{ x.item_ids.length ? t('tp.used_by', { n: x.item_ids.length }) : t('tp.unused') }}</small></span>
            <span class="tp-tg"><template v-if="canEdit && !x.hq">{{ t('edit') }}</template> ›</span>
          </button>
        </template>
        <p v-if="loaded && !allSections.length" class="muted tp-anone">{{ t('not_found') }}</p>
      </section>

      <!-- the templates, beside the chosen one -->
      <div v-else class="tp-side">
        <aside class="tp-card tp-list">
          <div class="tp-lh">
            <h2>{{ t('ot.tab') }}</h2>
            <span class="muted">{{ t('mx.n_tpl', { n: others.length }) }}</span>
          </div>
          <button v-if="note" type="button" class="tp-li pin" :class="{ on: sel === note.id }" :aria-current="sel === note.id ? 'true' : undefined"
            data-testid="ot-item-note" @click="choose(note.id)">
            <span class="tp-ico">{{ note.icon || '📝' }}</span>
            <span class="grow"><b>{{ note.title }}</b><small>🔒 {{ t('ot.note_pinned') }}</small></span>
          </button>
          <label class="tp-search"><MxIcon name="search" class="si" /><input v-model="search" :placeholder="t('mx.search_tpl')" /></label>
          <template v-for="s in sections" :key="s.p">
            <div class="tp-sh">{{ t('ot.p.' + s.p) }}</div>
            <button v-for="x in s.list" :key="x.id" type="button" class="tp-li" :class="{ on: sel === x.id }" :aria-current="sel === x.id ? 'true' : undefined"
              :data-testid="`ot-item-${x.name}`" @click="choose(x.id)">
              <span class="tp-ico">{{ x.icon || '➕' }}</span>
              <span class="grow"><b>{{ x.name }}<em v-if="x.hq" class="tp-hq" data-testid="ot-hq-tag">{{ t('ls.ot.hq') }}</em></b><small>{{ lineOf(x) }}</small>
                <small v-if="x.purpose === 'order_note'" class="tp-useline">{{ modesOf(x) }}</small>
                <small v-else class="tp-useline">{{ x.item_ids.length ? t('tp.used_by', { n: x.item_ids.length }) : t('tp.unused') }}</small></span>
            </button>
          </template>
          <div v-if="sel === -1" class="tp-li on" aria-current="true"><span class="tp-ico">{{ form.icon || '➕' }}</span><span class="grow"><b>{{ form.name || t('ot.new_title') }}</b></span></div>
          <div v-if="canEdit" class="tp-foot">
            <button data-help="ot-new" class="btn tp-newbtn" data-testid="ot-new" @click="newTemplate()">{{ t('ot.new') }}</button>
            <button data-help="ot-starters" v-if="!isHQ" type="button" class="btn link" data-testid="ot-starters" @click="openStarters">{{ t('nt.starters') }}</button>
          </div>
        </aside>
        <div class="tp-why"><b><MxIcon name="info" /> {{ t('ot.why_title') }}</b><br />{{ t('ot.why') }}</div>
      </div>

      <!-- the chosen template: a window over the store's list; elsewhere these two boxes are not there (display: contents) -->
      <div v-if="sel !== 0" :class="merchantLayout ? 'sheet-mask' : 'tp-flat'" @click.self="merchantLayout && closeWin()"
        @keydown.esc="merchantLayout && escWin($event)">
      <div ref="win" :class="merchantLayout ? 'sheet tp-win' : 'tp-flat'" :role="merchantLayout ? 'dialog' : undefined" :aria-modal="merchantLayout || undefined"
        :aria-label="merchantLayout ? form.name || t('ot.new_title') : undefined" :tabindex="merchantLayout ? -1 : undefined">
      <section class="tp-card tp-edit" data-testid="ot-editor">
        <div class="tp-eh"><h2>{{ form.id ? t('ot.edit') : t('ot.new_title') }}</h2>
          <span class="tp-kind">{{ merchantLayout && isNote && form.name.trim() ? form.name.trim() : purposeName(form.purpose) }}</span><span class="grow"></span>
          <LangsButton v-if="!isHQ" :base="base" :scope="form.id ? `option_template/${form.id}` : null" :name="form.name" :readonly="!canEdit" />
          <span v-if="form.id && !dirty" class="tp-saved">✓ {{ t('mx.saved') }}</span>
          <span v-else-if="canEdit" class="tp-dirty">{{ t('mx.unsaved') }}</span>
          <button v-if="merchantLayout" type="button" class="tp-x" :aria-label="t('close')" :title="t('close')" data-testid="ot-close" @click="closeWin">✕</button></div>
        <div class="tp-eb">
          <div v-if="!form.id" class="ot-starts" data-testid="ot-start">
            <span class="muted small">{{ t('ot.start') }}</span>
            <button v-for="p in starts" :key="p" type="button" class="ot-start" :class="{ on: form.purpose === p }" :data-testid="`ot-start-${p}`" @click="startFrom(p)">
              <b>{{ t('ot.p.' + p) }}</b><small>{{ t('ot.p.' + p + '_hint') }}</small></button>
          </div>
          <div v-if="isNote" class="banner small tp-note-fixed" data-testid="ot-note-fixed">🔒 {{ t('ot.note_fixed') }}</div>
          <div v-if="locked" class="banner small" data-testid="ot-hq-locked">🔒 {{ t('ls.ot.locked') }}</div>
          <div class="grid3" :class="{ 'tp-note-fields': merchantLayout && isNote }">
            <label class="field"><span>{{ t('ot.name') }}</span>
              <div class="tp-namebox">
                <details class="tp-icons">
                  <summary :title="t('mx.icon')">{{ form.icon || (isNote ? '📝' : '➕') }}</summary>
                  <div class="tp-iconlist"><button v-for="i in ICONS" :key="i" type="button" :class="{ on: form.icon === i }" :disabled="!editable"
                    @click="form.icon = i; ($event.target as HTMLElement).closest('details')?.removeAttribute('open')">{{ i }}</button></div>
                </details>
                <input v-model="form.name" maxlength="30" :disabled="!editable" data-testid="ot-name" /></div>
              <small class="muted">{{ t(isHQ ? 'ls.ot.name_hint' : 'mx.only_store') }}</small></label>
            <label class="field"><span>{{ t('ot.title') }}</span><input v-model="form.title" maxlength="20" :disabled="!editable" data-testid="ot-title" /></label>
            <template v-if="isNote">
              <label class="field" :class="{ wide: !merchantLayout, 'tp-note-placeholder': merchantLayout }"><span>{{ t('ot.placeholder') }}</span><input v-model="form.placeholder" maxlength="40" :disabled="!editable" data-testid="ot-placeholder" /></label>
              <label class="field tp-note-max"><span>{{ t('ot.max_chars') }}</span><input v-model.number="form.max_chars" type="number" min="1" max="200" :disabled="!editable" data-testid="ot-max-chars" /></label>
            </template>
            <template v-else-if="isOrder">
              <label class="field"><span>{{ t('ot.max') }}</span>
                <select v-model.number="form.max_select" :disabled="!editable" data-testid="ot-max">
                  <option :value="0">{{ t('tp.max_any') }}</option>
                  <option v-for="n in counts" :key="n" :value="n">{{ t('tp.max_n', { n }) }}</option>
                </select></label>
              <div class="wide ot-modes" data-testid="ot-modes"><span class="ot-ml">{{ t('ot.modes') }}</span>
                <label v-for="md in NOTE_MODES" :key="md" class="ot-mode" :class="{ on: form.modes.includes(md) }" :data-testid="`ot-mode-${md}`">
                  <input type="checkbox" :checked="form.modes.includes(md)" :disabled="!editable" @change="toggleMode(md)" />{{ t('ot.m.' + md) }}</label>
                <small class="muted">{{ t('ot.modes_hint') }}</small></div>
            </template>
            <template v-else>
              <label class="field"><span>{{ t('ot.min') }}</span>
                <select v-model.number="form.min_select" :disabled="!editable" data-testid="ot-min">
                  <option :value="0">{{ t('ot.min_0') }}</option>
                  <option v-for="n in counts" :key="n" :value="n">{{ t('tp.max_n', { n }) }}</option>
                </select></label>
              <label class="field"><span>{{ t('ot.max') }}</span>
                <select v-model.number="form.max_select" :disabled="!editable" data-testid="ot-max">
                  <option :value="0">{{ t('tp.max_any') }}</option>
                  <option v-for="n in counts" :key="n" :value="n">{{ t('tp.max_n', { n }) }}</option>
                </select></label>
              <label class="check wide"><input v-model="form.priced" type="checkbox" :disabled="!editable" data-testid="ot-priced" />{{ t('ot.priced') }}
                <small class="muted">{{ t('ot.priced_hint') }}</small></label>
              <label v-if="form.priced && form.max_select !== 1" class="check wide"><input v-model="form.allow_qty" type="checkbox" :disabled="!editable" data-testid="ot-qty" />{{ t('ot.allow_qty') }}</label>
              <label v-if="canTime" class="check wide"><input v-model="form.timed" type="checkbox" :disabled="!editable" data-testid="ot-timed" />{{ t('ot.timed') }}
                <small class="muted">{{ t('ot.timed_hint') }}</small></label>
            </template>
          </div>

          <div class="tp-sec tp-choice-title">
            <h3>{{ isNote ? t('ot.tags') : t('ot.rows') }}</h3>
            <span v-if="!merchantLayout && isNote" class="muted small">{{ t('ot.tags_hint') }}</span>
            <button v-if="merchantLayout && editable && form.rows.length < (isNote ? 20 : 50)" type="button" class="btn small tp-add-choice" data-testid="ot-add-row" @click="addRow">＋ {{ t('ot.add_row') }}</button>
          </div>
          <div v-if="merchantLayout && isNote" ref="tagList" class="tp-tag-list">
            <div v-for="(r, i) in form.rows" :key="i" class="tp-tag-row" :class="{ paused: r.off, 'drop-target': tagTarget === i && draggedTag !== i }"
              data-testid="ot-row" @dragover.prevent="tagTarget = draggedTag !== null ? i : null" @drop.prevent="dropTag(i)">
              <!-- not a <button>: Firefox starts no drag from one (review 21f1e0c F04-9) -->
              <span v-if="editable" class="tp-tag-grip" role="button" :tabindex="form.rows.length > 1 ? 0 : -1" :aria-disabled="form.rows.length < 2 || undefined"
                :title="t('mx.drag')" :aria-label="t('mx.drag')"
                aria-keyshortcuts="ArrowUp ArrowDown" :draggable="form.rows.length > 1" @dragstart="startTagDrag($event, i)" @dragend="endTagDrag"
                @keydown.up.prevent="moveTag(i, i - 1, true)" @keydown.down.prevent="moveTag(i, i + 1, true)"><MxIcon name="grip" :size="17" /></span>
              <div v-if="editable && form.rows.length > 1" class="tp-tag-steps">
                <button type="button" class="btn small" :disabled="i === 0" :aria-label="t('mx.move_up')" @click="moveTag(i, i - 1)">↑</button>
                <button type="button" class="btn small" :disabled="i === form.rows.length - 1" :aria-label="t('mx.move_down')" @click="moveTag(i, i + 1)">↓</button>
              </div>
              <input v-model="r.name" maxlength="30" :disabled="!editable" :aria-label="t('tp.col_name')" data-testid="ot-row-name" @keydown.enter.prevent="enterRow(i)" />
              <label class="tp-tag-off"><input v-model="r.off" type="checkbox" :disabled="!editable || !r.name.trim()" data-testid="ot-off" />{{ t('ot.col_off') }}</label>
              <button v-if="editable" type="button" class="tp-rm" :title="t('delete')" :aria-label="t('delete')" @click="removeRow(i)">×</button>
            </div>
          </div>
          <div v-else-if="form.rows.length" class="tp-tablewrap">
            <table class="tp-rows">
              <thead><tr><th v-if="priced" class="cd">{{ t('tp.col_code') }}</th><th>{{ t('tp.col_name') }}</th>
                <th v-if="priced" class="pr">{{ t('tp.col_price') }} ({{ cur }})</th>
                <th v-if="canTime && form.timed" class="mn">{{ t('ot.col_min') }}</th>
                <th v-if="priced" class="so">{{ t('ot.col_preset') }}</th>
                <th v-if="!isNote && !isHQ" class="so">{{ t('tp.col_sold') }}</th><th class="so">{{ t('ot.col_off') }}</th><th class="x"></th></tr></thead>
              <tbody>
                <tr v-for="(r, i) in form.rows" :key="i" :class="{ sold: r.sold_out || r.off }" data-testid="ot-row">
                  <td v-if="priced" class="cd"><input v-model="r.code" maxlength="12" placeholder="T01" :disabled="!editable" data-testid="ot-code" @input="r.code = r.code.toUpperCase().replace(/\s/g, '')" /></td>
                  <td><input v-model="r.name" maxlength="30" :disabled="!editable" data-testid="ot-row-name" @keydown.enter.prevent="!priced && enterRow(i)" /></td>
                  <td v-if="priced" class="pr"><span class="tp-money"><em>{{ sym }}</em><input v-model.number="r.price" type="number" min="0" step="0.01" placeholder="0.00" :disabled="!editable"
                    data-testid="ot-price" @keydown.enter.prevent="enterRow(i)" /></span></td>
                  <td v-if="canTime && form.timed" class="mn"><input v-model.number="r.mins" type="number" min="0" max="600" step="5" placeholder="0" :disabled="!editable"
                    data-testid="ot-mins" /></td>
                  <td v-if="priced" class="so"><input v-model="r.preset" type="checkbox" :disabled="!editable || !r.name.trim() || r.off || r.sold_out" :aria-label="t('ot.col_preset')"
                    data-testid="ot-preset" @change="setPreset(i)" /></td>
                  <td v-if="!isNote && !isHQ" class="so"><input v-model="r.sold_out" type="checkbox" :disabled="!canEdit || !r.name.trim()" :aria-label="t('tp.col_sold')" data-testid="ot-sold" /></td>
                  <td class="so"><input v-model="r.off" type="checkbox" :disabled="!editable || !r.name.trim()" :aria-label="t('ot.col_off')" data-testid="ot-off" /></td>
                  <td class="x"><button v-if="editable" class="tp-rm" :title="t('delete')" :aria-label="t('delete')" @click="removeRow(i)">✕</button></td>
                </tr>
              </tbody>
            </table>
          </div>
          <button v-if="!merchantLayout && editable && form.rows.length < (isNote ? 20 : 50)" type="button" class="tp-addrow" data-testid="ot-add-row" @click="addRow">＋ {{ t('ot.add_row') }}</button>

          <div v-if="current && !isNote && !isOrder" class="tp-use">
            <div class="tp-sec"><h3>{{ t('mx.linked') }}</h3><span class="tp-count">{{ t('mx.linked_n', { n: current.item_ids.length }) }}</span><span class="grow"></span>
              <button v-if="editable && merchantLayout" type="button" class="btn small tp-pick" :disabled="dirty" data-testid="ot-apply" @click="startApply">{{ t('mx.adjust') }}</button>
              <button v-else-if="editable" class="btn link" :disabled="dirty" @click="startApply">{{ t('mx.adjust') }}</button></div>
            <div class="tp-chiprow" data-testid="ot-use">
              <span v-for="it in linked" :key="it.id" class="tp-dish"><img v-if="merchantLayout && it.image_url" v-small="60" :src="it.image_url" alt="" loading="lazy" />{{ it.name }}</span>
              <span v-if="!linked.length" class="muted small">{{ t('tp.unused') }}</span>
            </div>
          </div>
          <!-- what its choices take from stock (docs/INVENTORY_DESIGN.md §6.2): the store's, and the head office's (locked in the copies, CHAIN_DESIGN §7.7) -->
          <TemplateStock v-if="current && stockBase && (form.purpose === 'addon' || form.purpose === 'flavor' || form.purpose === 'spec')"
            :base="base" :template-id="current.id" :can-edit="isHQ ? canEdit : (canEdit || can('inventory.manage')) && !locked" />
        </div>
        <div v-if="canEdit" class="tp-ef">
          <!-- above the buttons, not in the body: there they could be scrolled out of sight -->
          <div v-if="error" class="banner bad small tp-msg" role="alert" data-testid="ot-error">{{ error }}</div>
          <div v-if="notice && !dirty" class="banner ok small tp-msg" role="status" data-testid="ot-notice">{{ notice }}</div>
          <div class="grow">
            <button v-if="form.id && !isNote && !locked" class="tp-del" data-testid="ot-delete" @click="remove">{{ t('tp.delete') }}</button>
            <div class="muted small">{{ t(isHQ ? 'ls.ot.sync_hint' : 'mx.sync_hint') }}</div>
          </div>
          <button v-if="merchantLayout" type="button" class="btn" @click="closeWin">{{ t('close') }}</button>
          <button v-else-if="form.id && !isNote && !isOrder && !locked" class="btn" :disabled="dirty" data-testid="ot-apply" @click="startApply">{{ t('mx.apply_items') }}</button>
          <button class="btn primary" :disabled="busy || !form.name.trim() || !form.title.trim()" data-testid="ot-save" @click="save">{{ t('mx.save_changes') }}</button>
        </div>
      </section>

      <!-- what customers see, and the items using it (the store's window has them in the editor) -->
      <div class="tp-right">
        <div class="tp-card tp-pv" data-testid="ot-preview">
          <div class="tp-pvh"><b class="tp-eye"><MxIcon name="eye" :size="20" /> {{ t('mx.preview') }}</b><span v-if="!merchantLayout" class="muted small">{{ t('mx.live') }}</span></div>
          <div class="tp-pvbox warm">
            <div class="tp-pvt"><b>{{ form.title.trim() || '—' }}</b>
              <span class="muted small">{{ isNote ? t('nt.chars', { n: [...pvText].length, max: noteMax }) : ruleOf(form) }}</span></div>
            <div class="tp-chips" :class="{ tags: !priced }">
              <button v-for="(r, i) in live" :key="i" type="button" class="tp-chip" :class="{ on: pvOn.includes(r), off: r.sold_out }" :disabled="r.sold_out"
                :aria-pressed="pvOn.includes(r)" data-testid="ot-pv-opt" @click="togglePv(r)">
                <span v-if="priced" class="ck" aria-hidden="true">{{ pvOn.includes(r) ? '✓' : '' }}</span>
                <span class="nm">{{ r.name || '—' }}</span>
                <small v-if="canTime && form.timed && Number(r.mins)" class="mn">{{ minsText(Number(r.mins)) }}</small>
                <small v-if="priced && toMinor(r.price ?? 0)">+{{ m(toMinor(r.price ?? 0)) }}</small>
                <span v-if="r.sold_out" class="so">{{ t('mx.sold_out') }}</span>
              </button>
            </div>
            <textarea v-if="isNote" v-model="pvText" class="ot-pvnote" rows="3" :maxlength="noteMax" :placeholder="form.placeholder || t('note_ph')"
              :aria-label="form.title.trim() || t('nt.edit_note')" data-testid="ot-pv-note"></textarea>
            <div v-if="isOrder" class="muted small" style="margin-top:8px">{{ t('ot.order_hint') }}</div>
            <div v-if="priced" class="tp-pvsum">
              <span>{{ t('mx.tp_pv_picked', { n: pvOn.length }) }}</span><span class="grow"></span>
              <span v-if="pvMins" class="mn" data-testid="ot-pv-mins">{{ minsText(pvMins) }}</span>
              <b data-testid="ot-pv-sum">+{{ m(pvSum) }}</b>
            </div>
          </div>
        </div>
        <div v-if="!merchantLayout && current && !isNote && !isOrder" class="tp-card tp-linked">
          <div class="tp-pvh"><b>{{ t('mx.linked') }} <span class="muted" style="font-weight:500">{{ t('mx.linked_n', { n: linked.length }) }}</span></b>
            <button v-if="editable" class="btn link" :disabled="dirty" @click="startApply">{{ t('mx.manage') }}</button></div>
          <div v-for="it in linked.slice(0, 6)" :key="it.id" class="tp-lk">
            <img v-small="60" v-if="it.image_url" :src="it.image_url" alt="" loading="lazy" /><span v-else class="ph">🍽</span><span>{{ it.name }}</span></div>
          <div v-if="linked.length > 6" class="muted small" style="padding:6px 0">… +{{ linked.length - 6 }}</div>
          <div v-if="!linked.length" class="muted small" style="padding:10px 0">{{ t('mx.no_linked') }}</div>
          <button v-if="editable" class="btn block tp-adjust" :disabled="dirty" @click="startApply">{{ t('mx.adjust') }}</button>
        </div>
      </div>
      </div>
      </div>
    </div>

    <!-- ready-made templates -->
    <div v-if="starters.open" class="sheet-mask" @click.self="starters.open = false">
      <div class="sheet center tp-apply" data-testid="ot-starter-sheet">
        <div class="sheet-head"><h2>{{ t('nt.starters') }}</h2><div class="muted small">{{ t('nt.starters_hint') }}</div></div>
        <div class="sheet-body">
          <div class="ot-sets" data-testid="ot-sets"><span class="muted small">{{ t('ot.industry') }}</span>
            <button v-for="x in starters.sets" :key="x.key" type="button" class="ot-set" :class="{ on: starters.set === x.key }" :data-testid="`ot-set-${x.key}`"
              @click="pickSet(x.key)">{{ x.icon }} {{ x.name }}</button>
            <button type="button" class="ot-set" :class="{ on: !starters.set }" data-testid="ot-set-all" @click="pickSet('')">{{ t('ot.industry_all') }}</button>
          </div>
          <p v-if="curSet" class="muted small ot-sethint">{{ t('ot.industry_hint') }}</p>
          <label v-for="s in shownStarters" :key="s.key" class="ot-st" :class="{ on: starters.chosen.includes(s.key), off: s.added }" :data-testid="`ot-starter-${s.key}`">
            <input v-model="starters.chosen" type="checkbox" :value="s.key" :disabled="s.added" />
            <div><b>{{ s.icon }} {{ s.name }}</b> <span class="muted small">{{ t('ot.p.' + s.purpose) }}</span>
              <span v-if="s.added" class="tag" style="margin-inline-start:6px">{{ t('nt.added') }}</span>
              <small>{{ starterLine(s) }}</small>
              <small v-if="s.modes?.length">{{ modesOf(s) }}</small></div>
          </label>
          <div v-if="curSet && (curSet.note_title || curSet.note_tags.length)" class="ot-st note" data-testid="ot-set-note">
            <span aria-hidden="true">📝</span>
            <div><b>{{ t('ot.industry_note', { title: curSet.note_title || note?.title || '' }) }}</b>
              <small v-if="curSet.note_tags.length">{{ curSet.note_tags.join(' · ') }}</small></div>
          </div>
        </div>
        <div class="sheet-foot row">
          <button class="btn grow" @click="starters.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="(!starters.chosen.length && !curSet?.note_tags.length) || starters.busy" data-testid="ot-starters-add" @click="addStarters">{{ t('nt.add_n', { n: starters.chosen.length }) }}</button>
        </div>
      </div>
    </div>

    <div v-if="apply.open && current" class="sheet-mask" @click.self="apply.open = false" @keydown.esc="apply.open = false">
      <div class="sheet center tp-apply" data-testid="ot-apply-sheet">
        <div class="sheet-head row between"><h2>{{ t('ot.apply_title', { name: current.name }) }}</h2><button class="btn link" @click="apply.open = false">✕</button></div>
        <div class="sheet-body">
          <p class="muted small" style="margin-top:0">{{ t('ot.apply_hint') }}</p>
          <div v-for="c in cats" :key="c.id" class="tp-cat">
            <label class="tp-ch head"><input type="checkbox" :disabled="!c.items.some(mine)"
              :checked="c.items.some(mine) && c.items.filter(mine).every(i => apply.ids.includes(i.id))" @change="toggleCat(c)" /><b>{{ c.name }}</b></label>
            <label v-for="it in c.items" :key="it.id" class="tp-ch" :class="{ muted: !mine(it) }" :data-testid="`ot-dish-${it.name}`">
              <input type="checkbox" :disabled="!mine(it)" :checked="mine(it) && apply.ids.includes(it.id)" @change="toggleItem(it.id)" />
              <span><em v-if="it.code">{{ it.code }}</em>{{ it.name }}<em v-if="!mine(it)" class="tp-hq" data-testid="ot-dish-hq">{{ t('ls.ot.hq') }}</em></span></label>
          </div>
          <div v-if="apply.error" class="banner bad small" data-testid="ot-apply-error">{{ apply.error }}</div>
        </div>
        <div class="sheet-foot row"><button class="btn grow" @click="apply.open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="apply.busy" data-testid="ot-apply-save" @click="saveApply">{{ t('tp.save') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.tp-page { container-type: inline-size; --pink: #fbeae3; --pink-line: #efb9a8; --card: #fffdf9; --line: #eadfce; }
.tp-intro { color: #5b4636; margin: 0 0 12px; font-size: 14.5px; }
.tp-hq { font-style: normal; font-size: 11px; font-weight: 600; color: #8a5a00; background: #fbefd5; border-radius: 6px; padding: 1px 6px; margin-inline-start: 6px; }
.tp-wrap { display: grid; grid-template-columns: 280px minmax(0, 1fr) 330px; gap: 16px; align-items: start; }
.tp-card { background: var(--card); border: 1px solid var(--line); border-radius: 12px; min-width: 0; }
.tp-side, .tp-right { display: grid; gap: 14px; min-width: 0; }
.tp-list { padding: 14px 0 10px; }
.tp-lh { display: flex; align-items: baseline; justify-content: space-between; padding: 0 16px 10px; }
.tp-lh h2, .tp-eh h2 { font-size: 19px; color: #2f1810; }
.tp-search { position: relative; display: block; margin: 10px 14px; }
.tp-search .si { position: absolute; inset-inline-start: 10px; top: 50%; transform: translateY(-50%); color: #8a7464; font-size: 16px; pointer-events: none; }
.tp-search input { padding-inline-start: 32px; background: #fff; }
.tp-sh { padding: 8px 16px 4px; font-size: 12.5px; font-weight: 700; color: #8a7464; }
.tp-li { width: 100%; border: 0; border-bottom: 1px solid #f0e6d8; background: none; padding: 12px 16px; display: flex; gap: 12px; align-items: flex-start;
  text-align: start; font: inherit; cursor: pointer; color: var(--ink); border-inline-start: 3px solid transparent; }
.tp-li:hover { background: #fbf4ea; }
.tp-li.on { background: var(--pink); border-inline-start-color: var(--brand); }
.tp-li.on b { color: var(--brand); }
.tp-li.pin { background: #fdf3e2; }
.tp-li.pin.on { background: var(--pink); }
.tp-li b { display: block; overflow-wrap: anywhere; font-size: 15.5px; } .tp-li small { display: block; color: #6f5a4b; font-size: 13px; margin-top: 2px; overflow-wrap: anywhere; }
.tp-ico { width: 38px; height: 38px; border-radius: 10px; display: grid; place-items: center; font-size: 20px; flex: none; background: #f6ecdd; }
.tp-foot { padding: 12px 14px 4px; display: grid; gap: 6px; }
.tp-newbtn { width: 100%; color: var(--brand); border-color: var(--pink-line); background: #fff; }
.tp-why { background: #fdf3e2; border: 1px solid #f0dcb8; color: #5b3a12; border-radius: 12px; padding: 12px 14px; font-size: 13.5px; line-height: 1.6; }
.tp-why b { font-size: 15px; color: #3b2418; }
.tp-eh { padding: 16px 20px 6px; display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
.tp-kind { background: #f6ecdd; color: #6f5a4b; border-radius: 999px; padding: 2px 10px; font-size: 12.5px; font-weight: 700; }
.tp-saved { background: #e6f2e2; color: #2f7a2a; border-radius: 999px; padding: 3px 12px; font-size: 13px; font-weight: 700; }
.tp-dirty { background: #fdf0d8; color: #9a5b06; border-radius: 999px; padding: 3px 12px; font-size: 13px; font-weight: 700; }
.tp-eb { padding: 6px 20px 16px; display: grid; gap: 10px; }
.ot-starts { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.ot-modes { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; margin: 2px 0 10px; }
.ot-modes .ot-ml { color: #3b2418; font-weight: 600; font-size: 14px; margin-inline-end: 4px; }
.ot-modes small { flex-basis: 100%; }
.ot-mode { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; cursor: pointer; font-size: 14px; }
.ot-mode.on { border-color: var(--brand); background: var(--pink); color: var(--brand); font-weight: 600; }
.ot-sets { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-bottom: 8px; }
.ot-sets > .small { flex-basis: 100%; }
.ot-set { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; font-size: 14px; cursor: pointer; color: var(--ink); }
.ot-set.on { border-color: var(--brand); background: var(--pink); color: var(--brand); font-weight: 700; }
.ot-sethint { margin: 0 0 8px; }
.ot-st.note { background: #fdf3e2; border-style: dashed; cursor: default; }
.tp-chip .mn, .tp-pvsum .mn { color: #6f5a4b; font-weight: 600; white-space: nowrap; }
.ot-starts > .small { grid-column: 1 / -1; }
.ot-start { border: 1px solid var(--line); background: #fff; border-radius: 10px; padding: 10px 12px; text-align: start; font: inherit; cursor: pointer; color: var(--ink); }
.ot-start small { display: block; color: #6f5a4b; font-size: 12.5px; margin-top: 2px; }
.ot-start.on { border-color: var(--brand); background: var(--pink); }
.ot-start.on b { color: var(--brand); }
.grid3 { display: grid; grid-template-columns: 1.3fr 1.2fr 130px 130px; gap: 0 14px; align-items: start; padding-bottom: 4px; border-bottom: 1px solid var(--line); }
.grid3 .wide { grid-column: 1 / -1; }
.grid3 .check { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; margin: 4px 0 8px; }
.grid3 .field > span:first-child { color: #3b2418; font-weight: 600; font-size: 14px; }
.grid3 input, .grid3 select { background: #fff; }
.tp-namebox { display: flex; gap: 8px; align-items: center; }
.tp-icons { position: relative; flex: none; }
.tp-icons summary { list-style: none; cursor: pointer; width: 40px; height: 40px; border-radius: 9px; display: grid; place-items: center; font-size: 19px; background: #f6ecdd; }
.tp-icons summary::-webkit-details-marker { display: none; }
.tp-iconlist { position: absolute; z-index: 5; top: 46px; inset-inline-start: 0; background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 6px;
  display: grid; grid-template-columns: repeat(6, 32px); gap: 4px; box-shadow: 0 8px 24px rgba(0,0,0,.15); }
.tp-iconlist button { border: 1px solid transparent; background: none; border-radius: 6px; font-size: 18px; height: 32px; cursor: pointer; }
.tp-iconlist button.on { border-color: var(--brand); background: var(--pink); }
.tp-sec { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.tp-sec h3 { font-size: 17px; color: #2f1810; }
.tp-count { background: var(--pink); color: var(--brand); border-radius: 999px; padding: 1px 10px; font-size: 13px; font-weight: 700; }
.tp-tablewrap { border: 1px solid var(--line); border-radius: 10px; overflow-x: auto; }
.tp-rows { width: 100%; border-collapse: collapse; }
.tp-rows th { background: #f4ebde; font-size: 13.5px; font-weight: 600; color: #3b2418; text-align: start; padding: 8px 6px; }
.tp-rows td { padding: 6px; border-top: 1px solid #f0e6d8; }
.tp-rows input:not([type=checkbox]) { width: 100%; min-width: 0; background: #fff; padding: 6px 9px; }
.tp-rows .cd { width: 92px; } .tp-rows .pr { width: 140px; }
.tp-rows .so { width: 56px; text-align: center; } .tp-rows .x { width: 40px; text-align: center; } .tp-rows .mn { width: 86px; }
.tp-rows tr.sold td { background: #f7f2ea; }
.tp-rows tr.sold input:not([type=checkbox]), .tp-rows tr.sold .tp-money { color: #a8927f; background: #f7f2ea; }
.tp-money { display: flex; align-items: center; border: 1px solid var(--line); border-radius: 8px; background: #fff; padding-inline-start: 8px; }
.tp-money em { font-style: normal; color: #5b4636; font-weight: 600; }
.tp-money input { border: 0 !important; text-align: end; outline: 0; }
.tp-money:focus-within { outline: 2px solid var(--brand); outline-offset: -1px; }
.tp-eye { display: inline-flex; align-items: center; gap: 8px; }
.tp-rm { border: 0; background: none; color: #5b4636; font-size: 15px; cursor: pointer; padding: 4px 8px; }
.tp-addrow { border: 1px dashed #cdb89f; background: #fffaf3; border-radius: 10px; padding: 12px; font: inherit; font-weight: 700; color: var(--brand); cursor: pointer; }
.tp-addrow:hover { background: var(--pink); }
.tp-use { border-top: 1px solid var(--line); padding-top: 12px; display: grid; gap: 8px; }
.tp-chiprow { display: flex; flex-wrap: wrap; gap: 8px; }
.tp-dish { border: 1px solid var(--line); background: #fff; border-radius: 8px; padding: 5px 14px; font-weight: 600; }
.tp-ef { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 14px 20px; border-top: 1px solid var(--line); }
.tp-del { border: 0; background: none; padding: 0; color: var(--brand); font: inherit; font-weight: 700; cursor: pointer; margin-bottom: 4px; }
.tp-ef .btn { background: #fff; } .tp-ef .btn.primary { background: var(--brand); color: #fff; }
.tp-pv, .tp-linked { padding: 14px 16px; }
.tp-pvh { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-bottom: 12px; border-bottom: 1px solid var(--line); margin-bottom: 12px; font-size: 16px; }
.tp-pvbox { background: #f8f1e6; border-radius: 10px; padding: 12px 14px; }
.tp-pvt { display: flex; justify-content: space-between; align-items: baseline; gap: 8px; margin-bottom: 10px; font-size: 16px; }
.tp-pvt b { overflow-wrap: anywhere; min-width: 0; }
.tp-pvt .small { flex: none; }
.tp-chips { display: grid; gap: 8px; }
.tp-chips.tags { display: flex; flex-wrap: wrap; }
.tp-chip { display: flex; align-items: center; gap: 10px; border: 1px solid #e3d3bd; border-radius: 8px; background: #fff; padding: 8px 12px; font: inherit; cursor: pointer; text-align: start; color: var(--ink); }
.tp-chip .ck { width: 18px; height: 18px; border: 1.5px solid #b9a48e; border-radius: 4px; display: grid; place-items: center; font-size: 12px; color: #fff; flex: none; }
.tp-chip .nm { flex: 1; min-width: 0; overflow-wrap: anywhere; font-weight: 600; }
.tp-chip small { color: var(--brand); font-weight: 700; white-space: nowrap; }
.tp-chip.on { background: var(--pink); border-color: var(--brand); }
.tp-chip.on .ck { background: var(--brand); border-color: var(--brand); }
.tp-chip.off { border-style: dashed; background: #f7f2ea; cursor: not-allowed; }
.tp-chip.off .nm, .tp-chip.off small { color: #a8927f; }
.tp-chip.off .ck { visibility: hidden; }
.tp-chip .so { background: #e6dccd; color: #6f5a4b; border-radius: 999px; padding: 1px 8px; font-size: 12px; font-weight: 700; }
.tp-ch em { font-style: normal; font-size: 11px; font-weight: 700; background: #3b2418; color: #f4dfa8; border-radius: 4px; padding: 0 4px; margin-inline-end: 6px; }
.ot-pvnote { width: 100%; margin-top: 10px; background: #fff; resize: vertical; font: inherit; }
.tp-pvsum { display: flex; align-items: baseline; gap: 6px; border-top: 1px solid var(--line); margin-top: 12px; padding-top: 10px; color: #6f5a4b; font-size: 14px; }
.tp-pvsum b { color: var(--brand); font-size: 19px; margin-inline-start: 6px; }
.tp-lk { display: flex; align-items: center; gap: 14px; padding: 8px 0; border-bottom: 1px solid #f0e6d8; font-weight: 600; }
.tp-lk img, .tp-lk .ph { width: 64px; height: 56px; border-radius: 8px; object-fit: cover; flex: none; }
.tp-lk .ph { background: #f3e9da; display: grid; place-items: center; font-size: 20px; }
.tp-adjust { margin-top: 12px; background: #fff; }
.tp-apply { max-width: 620px; }
.tp-cat { margin-bottom: 10px; display: flex; flex-wrap: wrap; gap: 6px; }
.tp-ch { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; cursor: pointer; }
.tp-ch.head { flex-basis: 100%; border: 0; padding: 4px 0; }
.ot-st { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 9px 12px; margin-bottom: 8px; cursor: pointer; }
.ot-st.on { border-color: var(--brand); background: var(--pink); }
.ot-st.off { opacity: .6; cursor: default; }
.ot-st small { display: block; color: #6f5a4b; font-size: 12.5px; margin-top: 2px; overflow-wrap: anywhere; }
@container (max-width: 1150px) {
  .tp-wrap { grid-template-columns: 250px minmax(0, 1fr); }
  .tp-right { grid-column: 2; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); align-items: start; }
  .grid3 { grid-template-columns: 1fr 1fr; }
  .ot-starts { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@container (max-width: 760px) {
  .tp-wrap { grid-template-columns: 1fr; }
  .tp-right { grid-column: auto; grid-template-columns: 1fr; }
  .tp-list { display: flex; flex-wrap: wrap; gap: 8px; padding: 10px; }
  .tp-lh, .tp-search, .tp-sh { flex-basis: 100%; margin: 0; padding: 0; }
  .tp-li { width: auto; flex: 1 1 200px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
  .tp-li .tp-useline { display: none; }
  .tp-foot { flex-basis: 100%; padding: 4px 0 0; }
  .tp-why { display: none; }
  .tp-eh, .tp-eb { padding-inline: 12px; }
  .tp-ef { padding: 12px; } .tp-ef .btn { flex: 1 1 auto; } .tp-ef > .grow { flex-basis: 100%; }
  .grid3 { grid-template-columns: 1fr; }
  .ot-starts { grid-template-columns: 1fr; }
  .tp-rows .cd { width: 70px; } .tp-rows .pr { width: 96px; } .tp-rows .so { width: 44px; } .tp-rows .x { width: 30px; } .tp-rows .mn { width: 60px; }
  .tp-rows th, .tp-rows td { padding: 5px 3px; }
  .tp-rows input:not([type=checkbox]) { padding: 6px 5px; }
}
.tp-flat { display: contents; }
.tp-msg { flex-basis: 100%; }

/* the store's page: every template in one card, a row each; the chosen one in a window over it. The page is no
   container here: some browsers hold a fixed child (the window) inside its container instead of the screen */
.merchant-templates { container-type: normal; }
.merchant-templates .tp-wrap { display: block; }
.merchant-templates .tp-card { border-radius: 14px; }
.tp-all { container-type: inline-size; overflow: hidden; }
.tp-ah { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 12px; padding: 16px 20px; }
.tp-ah h2 { font-size: 19px; color: #2f1810; }
.tp-ah .tp-search { flex: 1 1 200px; max-width: 320px; margin: 0; margin-inline-start: 8px; }
.tp-aa { display: flex; flex-wrap: wrap; gap: 10px; margin-inline-start: auto; }
.tp-aa .btn:not(.primary) { border-color: var(--pink-line); color: var(--brand); }
.tp-aa .btn:not(.primary):hover, .tp-add-choice:hover, .tp-pick:hover:not(:disabled) { background: var(--pink); }
.tp-add-choice, .tp-pick { border-color: var(--pink-line); color: var(--brand); }
.tp-amsg { margin: 0 20px 14px; }
.tp-ag { padding: 7px 20px; border-block: 1px solid var(--line); background: #f8f1e6; font-size: 13px; color: #6f5a4b; }
.tp-tr { display: grid; grid-template-columns: 42px minmax(130px, 1fr) minmax(0, 2.2fr) minmax(120px, .9fr) auto; gap: 6px 18px; align-items: center;
  width: 100%; border: 0; padding: 14px 20px; background: none; font: inherit; color: var(--ink); text-align: start; cursor: pointer; }
.tp-tr + .tp-tr { border-top: 1px solid #f0e6d8; }
.tp-tr:hover { background: #fbf4ea; }
.tp-tr:focus-visible { outline: 2px solid var(--brand); outline-offset: -2px; }
.tp-tr .tp-ico { width: 42px; height: 42px; }
.tp-tn b { display: block; font-size: 16px; overflow-wrap: anywhere; }
.tp-tn small, .tp-tu small { display: block; margin-top: 2px; color: #6f5a4b; font-size: 13px; overflow-wrap: anywhere; }
.tp-tc { display: flex; flex-wrap: wrap; gap: 6px; min-width: 0; }
.tp-tco { border-radius: 7px; padding: 3px 10px; background: #f6ecdd; font-size: 13.5px; overflow-wrap: anywhere; }
.tp-tco small { color: var(--brand); font-size: 12.5px; font-weight: 700; }
.tp-tco.out { background: #eee7dc; color: #8a7464; } .tp-tco.out small { color: inherit; }
.tp-tco.more { background: none; padding-inline: 2px; color: #6f5a4b; }
.tp-tu { font-size: 14px; }
.tp-tg { color: var(--brand); font-weight: 700; white-space: nowrap; }
.tp-anone { padding: 18px 20px; border-top: 1px solid var(--line); }
@container (max-width: 820px) {
  .tp-tr { grid-template-columns: 42px minmax(0, 1fr) auto; padding: 13px 14px; gap: 8px 12px; }
  .tp-tr :is(.tp-tc, .tp-tu) { grid-column: 2 / -1; }
  .tp-tc:empty { display: none; }
  .tp-tu { display: flex; flex-wrap: wrap; gap: 0 10px; color: #6f5a4b; font-size: 13px; } .tp-tu small { margin: 0; }
  .tp-tu:not(:has(*)) { display: none; }
  .tp-tg { grid-column: 3; grid-row: 1; }
  .tp-ah { padding: 12px 14px; } .tp-ag { padding-inline: 14px; } .tp-amsg { margin-inline: 14px; }
}
@container (max-width: 560px) {
  .tp-ah .tp-search { flex-basis: 100%; max-width: none; margin: 0; }
  .tp-aa { flex-basis: 100%; } .tp-aa .btn { flex: 1 1 auto; }
}

/* the window: its head and buttons stay, the form scrolls, what customers see is beside it */
.tp-win { display: grid; grid-template: auto minmax(0, 1fr) auto / minmax(0, 1fr) 320px; width: 100%; max-width: 1120px; max-height: min(100%, 940px);
  overflow: hidden; background: var(--card); outline: 0; }
.tp-win > .tp-edit { display: contents; }
.tp-win :is(.tp-eh, .tp-ef) { grid-column: 1 / -1; }
.tp-win .tp-eb { container-type: inline-size; grid-area: 2 / 1; align-content: start; overflow-y: auto; overscroll-behavior: contain;
  /* rows as tall as their content: a scrolling child (the choices table) would otherwise shrink to nothing in a short window */
  grid-auto-rows: max-content; }
.tp-win :is(.tp-eb, .tp-right) { scrollbar-width: thin; }
.tp-win > .tp-right { grid-area: 2 / 2; align-content: start; border-inline-start: 1px solid var(--line); background: #f8f1e6; overflow-y: auto; overscroll-behavior: contain; }
.tp-win .tp-pv { border: 0; border-radius: 0; background: none; }
.tp-x { width: 36px; height: 36px; flex: none; border: 0; border-radius: 8px; background: none; color: #5b4636; font-size: 17px; cursor: pointer; }
.tp-x:hover { background: #f6ecdd; }
.tp-win .grid3 .check { align-items: center; margin: 0; }
.tp-win .tp-rows .so { width: 72px; min-width: 40px; }
.tp-dish img { width: 30px; height: 30px; margin-inline: -8px 8px; border-radius: 6px; object-fit: cover; vertical-align: middle; }
@media (max-width: 899px) {
  /* one column that scrolls as a whole: the form, then what customers see */
  .tp-win { display: flex; max-height: min(100%, 94dvh); overflow-y: auto; overscroll-behavior: contain; }
  .tp-win > .tp-right, .tp-win > .tp-edit > * { flex: none; }
  .tp-win :is(.tp-eb, .tp-right) { overflow: visible; }
  .tp-win > .tp-right { order: 1; border-inline-start: 0; border-top: 1px solid var(--line); }
  .tp-win :is(.tp-eh, .tp-ef) { position: sticky; z-index: 6; }
  .tp-win .tp-eh { top: 0; background: var(--card); }
  .tp-win .tp-ef { order: 2; bottom: 0; }
}
@media (max-width: 559px) {
  /* the name and the cross on the first line, the languages and "saved" under them */
  .tp-win .tp-eh > :is(h2, .tp-kind, .tp-x) { order: -1; }
  .tp-win .tp-eh > .tp-x { margin-inline-start: auto; }
  .tp-win .tp-eh > .grow { flex-basis: 100%; margin-bottom: -10px; }
}

.merchant-templates :is(.tp-eh, .tp-eb, .tp-ef, .tp-pv) { padding: 16px 20px; }
.merchant-templates .tp-eh { border-block-end: 1px solid var(--line); }
.merchant-templates .tp-eb { gap: 12px; }
.merchant-templates .tp-note-fixed { color: #644627; background: #f9f0df; }
.merchant-templates .grid3 { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; padding-block-end: 16px; }
.merchant-templates .grid3 .field { min-width: 0; margin: 0; }
.merchant-templates .tp-note-fields { grid-template-columns: repeat(12, minmax(0, 1fr)); }
.merchant-templates .tp-note-fields > .field { grid-column: span 6; }
.merchant-templates .tp-note-fields > .tp-note-placeholder { grid-column: span 9; }
.merchant-templates .tp-note-fields > .tp-note-max { grid-column: span 3; }
.merchant-templates .tp-namebox input { min-width: 0; }
.merchant-templates .tp-choice-title { justify-content: space-between; }
.merchant-templates .ot-starts { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.merchant-templates .tp-rows { min-width: 280px; }
.merchant-templates .tp-rows input:not([type=checkbox]) { min-width: 80px; }
.merchant-templates .tp-rows .pr input { min-width: 64px; }
.merchant-templates .tp-rows .mn input { min-width: 52px; }
.tp-tag-list { display: grid; gap: 8px; }
.tp-tag-list:empty { display: none; }
.tp-tag-row {
  display: flex; align-items: center; gap: 4px; min-width: 0; border: 1px solid var(--line);
  border-radius: 8px; padding: 3px 6px; background: #fff;
}
.tp-tag-row.paused { background: #f7f2ea; }
.tp-tag-row.drop-target { outline: 2px solid var(--brand); outline-offset: -1px; }
.tp-tag-row > input { flex: 1; min-width: 0; border: 0; padding: 7px 6px; background: transparent; }
.tp-tag-grip {
  display: grid; place-items: center; width: 28px; height: 32px; flex: none; border: 0; border-radius: 5px;
  background: transparent; color: var(--muted); cursor: grab;
}
.tp-tag-grip[aria-disabled] { opacity: .4; cursor: default; }
.tp-tag-off { display: inline-flex; align-items: center; flex: none; gap: 4px; padding-inline: 3px; color: var(--muted); font-size: 12px; }
.tp-tag-off input { width: 15px; height: 15px; margin: 0; }
.tp-tag-row .tp-rm { flex: none; min-width: 30px; min-height: 32px; border-radius: 5px; padding: 0; font-size: 19px; }
.tp-tag-row .tp-rm:hover { background: var(--pink); color: var(--brand); }
.tp-tag-steps { display: none; }
.tp-tag-steps .btn { min-height: 30px; min-width: 26px; padding: 0; }
.merchant-templates .tp-ef { background: #fcf7ed; }

.merchant-templates .tp-pvbox { border: 1px solid var(--line); border-radius: 11px; background: var(--card); padding: 14px; }
.merchant-templates .tp-pvt { flex-wrap: wrap; align-items: flex-start; }
.merchant-templates .tp-pvt b { font-size: 17px; }
.merchant-templates .tp-chips { gap: 6px; }
.merchant-templates .tp-chip { flex-wrap: wrap; gap: 5px 8px; padding: 6px 9px; }
.merchant-templates .tags .tp-chip { width: fit-content; max-width: 100%; border-radius: 999px; }
.merchant-templates .ot-pvnote { display: block; }
@container (max-width: 440px) {
  .merchant-templates .tp-note-fields { grid-template-columns: minmax(0, 1fr); }
  .merchant-templates .tp-note-fields > .field { grid-column: 1; }
}
@media (pointer: coarse) {
  .tp-tag-grip { display: none; }
  .tp-tag-steps { display: grid; gap: 2px; }
}
</style>
