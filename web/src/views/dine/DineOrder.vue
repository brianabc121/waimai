<script lang="ts">
// A dish as it goes on the round: also what "one more" hands over from the bill.
export interface DeskLine { item_id: number; option_ids: number[]; note_tags: number[]; note: string }
</script>

<script setup lang="ts">
// Taking a round at a table by tapping (docs/DINE_IN_ORDER_DESIGN.md §7):
// categories on the left, dish tiles with pictures in the middle (one tap
// adds one; a dish with a required option or flavour notes opens the choice
// sheet), this round on the right, then "send to kitchen". Tapping a line of
// the round opens it again, to change it or write its item note. A phone shows the
// dishes as a list and the round in a bar at the bottom.
import { useNow } from '../../now'
import { imeKey } from '../../ime'
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, newKey, post } from '../../api'
import { isZh, mn, money, t } from '../../i18n'
import { can } from '../../session'
import '../../stockForce'
import { blocks, itemNote, minsOf, presets, tagsMissing, toggleTag, type Block } from '../../notes'
import type { Bill, DinePresets, Item, OptionGroup, Storefront, UsualNotes } from '../../types'
import NotePicker from '../NotePicker.vue'
import ItemRows from '../ItemRows.vue'
import { pickedRows } from '../../itemRows'
import { staffWords } from '../../itemWords'
import { dropTyping, findTag, sentNote, typingPart, usualShown } from '../../handNote'
import { MEM_LIMIT, memSections, memShown, storeFill } from '../../noteMemory'
import { forgetStaffNote, loadStaffMemory, staffMemory } from '../../staffMemory'
import NoteMemoryChips from '../NoteMemoryChips.vue'
import NoteMemoryManage from '../NoteMemoryManage.vue'
import { presetList, sinceText } from './strings'

const props = defineProps<{ bill: Bill; store: Storefront | null; presets: DinePresets | null; top: number[]; usual: UsualNotes; phone: boolean
  again: DeskLine | null; sent: { n: number; amt: number } }>()
const emit = defineEmits<{ back: []; sent: [bill: Bill, round: number]; bill: []; pay: []; move: []; guests: []; release: [] }>()

const cur = computed(() => props.store?.branch.currency ?? props.bill.order.currency)
const m = (v: number) => money(v, cur.value)
const now = useNow(30000)

// ---- the menu: dishes offered at the table ----
const TOP = -1
const cats = computed(() => {
  const list = (props.store?.categories ?? []).map(c => ({ ...c, items: c.items.filter(i => i.dine_in_available !== false) })).filter(c => c.items.length)
  const all = new Map(list.flatMap(c => c.items).map(i => [i.id, i]))
  const top = props.top.map(id => all.get(id)).filter((x): x is Item => !!x)
  return top.length ? [{ id: TOP, name: t('dd.top'), name_en: t('dd.top'), sort: -1, items: top }, ...list] : list
})
const items = computed(() => new Map(cats.value.flatMap(c => c.items).map(i => [i.id, i])))
const catId = ref<number | null>(null)
watch(cats, c => { if (catId.value === null || !c.some(x => x.id === catId.value)) catId.value = c[0]?.id ?? null }, { immediate: true })
const shownItems = computed(() => cats.value.find(c => c.id === catId.value)?.items ?? [])
const photos = computed(() => props.presets?.show_photos !== false)

// ---- this round, kept on this device until it is sent ----
interface Line extends DeskLine { key: string; qty: number }
// force: something sold out by its stock is sold anyway (仍然卖,
// docs/INVENTORY_DESIGN.md §7.3)
// expect: the new total the waiter confirmed, sent again with the same key
// after a lost answer (review 5b80f72 F02-3)
interface Saved { lines: Line[]; tags: string[]; key: string; force?: boolean; expect?: number | null }
const storeKey = `dd-round:${props.bill.session_id}`
function restore(): Saved {
  try {
    const v = JSON.parse(sessionStorage.getItem(storeKey) || 'null')
    if (v && Array.isArray(v.lines) && Array.isArray(v.tags) && typeof v.key === 'string') return v
  } catch { /* ignore */ }
  return { lines: [], tags: [], key: newKey() }
}
const round = reactive<Saved>(restore())
// the new total the server reported, waiting for the waiter's yes
const changed = ref<number | null>(null)
// a round changed is another request: a new key, and a total confirmed for
// it before no longer holds (review 5b80f72 F02-40)
watch(() => [round.lines, round.tags], () => { round.key = newKey(); round.expect = null; changed.value = null }, { deep: true })
// A sent or dropped round starts over with a new key. The screen closes right
// after, before the watcher below runs, so it is saved here at once.
function reset() {
  round.lines = []; round.tags = []; round.key = newKey(); round.force = false; round.expect = null
  try { sessionStorage.removeItem(storeKey) } catch { /* private mode */ }
}
watch(round, s => { try { sessionStorage.setItem(storeKey, JSON.stringify(s)) } catch { /* private mode */ } }, { deep: true })

const lineKey = (l: DeskLine) => `${l.item_id}:${[...l.option_ids].sort((a, b) => a - b).join(',')}:${[...l.note_tags].sort((a, b) => a - b).join(',')}:${l.note.trim()}`
function addLine(l: DeskLine, qty = 1) {
  const key = lineKey(l)
  const ex = round.lines.find(x => x.key === key)
  if (ex) ex.qty = Math.min(99, ex.qty + qty)
  else round.lines.push({ ...l, option_ids: [...l.option_ids], note_tags: [...l.note_tags], key, qty })
  sel.value = key
}
const sel = ref('')
const unit = (l: DeskLine) => {
  const it = items.value.get(l.item_id)
  if (!it) return 0
  const opts = new Map(it.groups.flatMap(g => g.options).map(o => [o.id, o]))
  return it.price + l.option_ids.reduce((s, id) => s + (opts.get(id)?.price_delta ?? 0), 0)
}
const count = computed(() => round.lines.reduce((s, l) => s + l.qty, 0))
const total = computed(() => round.lines.reduce((s, l) => s + unit(l) * l.qty, 0))
const qtyOf = (it: Item) => round.lines.filter(l => l.item_id === it.id).reduce((s, l) => s + l.qty, 0)
const catCount = (c: { items: Item[]; id: number }) => c.id === TOP ? 0 : c.items.reduce((s, i) => s + qtyOf(i), 0)
// a line's choices as every page writes them (itemRows.ts): portions counted from the ids
function lineRows(l: DeskLine) {
  const it = items.value.get(l.item_id)
  if (!it) return []
  const picks: Record<number, number> = {}
  for (const id of l.option_ids) picks[id] = (picks[id] ?? 0) + 1
  return pickedRows(it, picks, l.note_tags, l.note, staffWords(cur.value), { option: mn })
}
// − on the phone's list: the plain line of the item, else its last line
// (one with a note has no plain one; review 5b80f72 F02-15)
function less(it: Item) {
  const mine = round.lines.filter(l => l.item_id === it.id)
  const l = mine.find(l => !l.option_ids.length && !l.note_tags.length && !l.note) ?? mine[mine.length - 1]
  if (l) setQty(l, -1)
}
function setQty(l: Line, d: number) {
  l.qty = Math.min(99, l.qty + d)
  if (l.qty <= 0) round.lines.splice(round.lines.indexOf(l), 1)
}
const roundNo = computed(() => new Set(props.bill.order.items.map(i => i.batch_seq)).size + 1)
const roundTags = computed(() => presetList(props.presets, 'round_tags'))
// 整轮备注: the store's choices and what was written by hand for this round,
// each up to 20 characters, ten at most (the server's limits, cleanTags)
const MAX_ROUND_TAGS = 10
function toggleRound(x: string) {
  const i = round.tags.indexOf(x)
  if (i >= 0) round.tags.splice(i, 1)
  else if (round.tags.length < MAX_ROUND_TAGS) round.tags.push(x)
}
const roundWritten = computed(() => round.tags.filter(x => !roundTags.value.includes(x)))
// 我常写: the round notes this staff member wrote before, a tap to add
// (docs/NOTE_MEMORY_DESIGN.md §6.1)
const roundMine = computed(() => memShown(staffMemory.value, 'round', { skip: roundTags.value }).filter(x => !round.tags.includes(x)))
const roundWrite = reactive({ open: false, text: '' })
function addRoundWritten() {
  const x = roundWrite.text.trim().slice(0, 20)
  if (x && !round.tags.includes(x) && round.tags.length < MAX_ROUND_TAGS) round.tags.push(x)
  Object.assign(roundWrite, { open: false, text: '' })
}
// a line with nothing in its item note shows ✎ 备注, which opens it there
const lineHasNote = (l: DeskLine) => !!l.note || (itemNote(items.value.get(l.item_id))?.tags ?? []).some(x => l.note_tags.includes(x.id))

// ---- sold out by its stock: 仍然卖, for those who may set items sold out ----
const mayForce = (x: { sold_out?: boolean; auto_out?: boolean }) => !!x.sold_out && !!x.auto_out && can('menu.soldout')
function forceOK(x: { name: string; name_en?: string; sold_out?: boolean; auto_out?: boolean }): boolean {
  if (!x.sold_out) return true
  if (!mayForce(x) || !confirm(t('kc.force.ask', { name: mn(x) }))) return false
  round.force = true
  return true
}

// ---- tapping a dish ----
// a dish with option templates (加料, 甜度…) opens the sheet too, so they can be picked
const hasTags = (it: Item) => (it.notes ?? []).some(n => !n.free && n.tags.length > 0)
const needsSheet = (it: Item) => it.groups.some(g => g.min_select > 0 || g.template_id) || hasTags(it)
function tapDish(it: Item) {
  if (!forceOK(it)) return
  if (needsSheet(it)) openSheet(it)
  else addLine({ item_id: it.id, option_ids: [], note_tags: [], note: '' })
}

// the choice sheet: options (paid, maybe required), flavour notes (free), how many
const sheet = reactive<{ item: Item | null; chosen: number[]; tags: number[]; qty: number; editing: string; text: string }>(
  { item: null, chosen: [], tags: [], qty: 1, editing: '', text: '' })
function openSheet(it: Item, l?: Line, toNote = false) {
  // a new line starts with the choices the store picked to start with (中杯)
  Object.assign(sheet, { item: it, chosen: l ? [...l.option_ids] : Object.keys(presets(it)).map(Number), tags: l ? [...l.note_tags] : [], qty: l?.qty ?? 1,
    editing: l?.key ?? '', text: l?.note ?? '' })
  if (toNote) void nextTick(() => document.querySelector('[data-testid="dd-item-note"]')?.scrollIntoView({ block: 'nearest' }))
}
// every dish has its item note, so every line opens again
function editLine(l: Line, toNote = false) { const it = items.value.get(l.item_id); sel.value = l.key; if (it) openSheet(it, l, toNote) }

// ---- the item note: the store's tags, what staff write often, and a box ----
// (docs/DINE_IN_ORDER_DESIGN.md §14) The box is always open and what is in it
// goes with the line, with no "Add" to press first. 常用 (docs/NOTE_MEMORY_DESIGN.md
// §6.1) are this staff member's own words, this item's first; the store's
// 常写的 (what all staff wrote most on it) fill up the row, dashed. A tap puts
// one in the box.
const noteMax = computed(() => sheetNote.value?.max_chars ?? 50)
const tagNames = computed(() => (sheetNote.value?.tags ?? []).flatMap(x => [x.name, mn(x)]))
const mine = computed(() => sheet.item ? memShown(staffMemory.value, 'item', { itemId: sheet.item.id, skip: tagNames.value }) : [])
const usual = computed(() => sheet.item
  ? storeFill(mine.value, usualShown(props.usual[sheet.item.id], tagNames.value).map(u => u.text), MEM_LIMIT.item) : [])
const memOpen = ref(false)
const memList = computed(() => memSections(staffMemory.value, ['item', 'round', 'table', 'order', 'inner'], sheet.item?.id))
onMounted(() => { if (!staffMemory.value) void loadStaffMemory() })
// while typing: what the store has that fits stands out, the rest fades
const noteFocus = ref(false)
const typing = computed(() => typingPart(sheet.text))
const typedDone = computed(() => noteFocus.value && !!typing.value && !/[，,]\s*$/.test(sheet.text) && ![...mine.value, ...usual.value].includes(typing.value))
// a store tag the typed words find: Enter picks it, as on the delivery desk
const tagHit = computed(() => typedDone.value ? findTag(sheetNote.value?.tags ?? [], x => mn(x), typing.value) : null)
function noteEnter(e: KeyboardEvent) {
  // the Enter that picks a word in an input method is not ours (review R11 F02-11)
  if (imeKey(e)) return
  e.preventDefault()
  const g = sheetNote.value, x = tagHit.value
  if (!g || !x) return
  if (!sheet.tags.includes(x.id)) sheet.tags = toggleTag(sheet.tags, g, x.id)
  sheet.text = dropTyping(sheet.text)
}
const hasNote = computed(() => !!sheet.text.trim() || (sheetNote.value?.tags ?? []).some(x => sheet.tags.includes(x.id)))
const portions = (id: number) => sheet.chosen.filter(x => x === id).length
// Staff may take one choice more than once wherever more than one may be
// picked, as on the delivery desk (九层塔 ×3); a single choice stays one, unless
// its template allows portions. The group's limit counts kinds, not portions.
const MAX_PORTIONS = 20
const several = (g: OptionGroup) => g.max_select !== 1 || !!g.qty
// a tap on a chosen one: one more of it, where portions are allowed (− takes one off)
function toggleOpt(g: OptionGroup, id: number) {
  const o = g.options.find(x => x.id === id)
  if (o && !sheet.chosen.includes(id) && !forceOK(o)) return
  const inGroup = g.options.filter(o => sheet.chosen.includes(o.id)).map(o => o.id)
  if (sheet.chosen.includes(id)) {
    if (!several(g)) sheet.chosen = sheet.chosen.filter(x => x !== id)
    else if (portions(id) < MAX_PORTIONS) sheet.chosen = [...sheet.chosen, id]
    return
  }
  if (g.max_select === 1) sheet.chosen = sheet.chosen.filter(x => !inGroup.includes(x))
  else if (new Set(inGroup).size >= g.max_select) return
  sheet.chosen = [...sheet.chosen, id]
}
function lessOpt(id: number) { const i = sheet.chosen.lastIndexOf(id); if (i >= 0) sheet.chosen = sheet.chosen.filter((_, k) => k !== i) }
const sheetBlocks = computed<Block[]>(() => sheet.item ? blocks(sheet.item) : [])
const sheetNote = computed(() => itemNote(sheet.item ?? undefined))
const missing = computed(() => {
  if (!sheet.item) return null
  const g = sheet.item.groups.find(g => new Set(g.options.filter(o => sheet.chosen.includes(o.id)).map(o => o.id)).size < g.min_select)
  return g ?? tagsMissing(sheet.item, sheet.tags)
})
const sheetUnit = computed(() => sheet.item ? unit({ item_id: sheet.item.id, option_ids: sheet.chosen, note_tags: [], note: '' }) : 0)
// what is chosen so far, under the item's name at the top and written as the
// round's line will be (brian 2026-12-19: one way of showing an item's details)
const sheetRows = computed(() => sheet.item
  ? lineRows({ item_id: sheet.item.id, option_ids: sheet.chosen, note_tags: sheet.tags, note: sentNote(sheet.text) }) : [])
function groupHint(g: OptionGroup) {
  const kind = g.max_select === 1 ? t('dd.paid_single') : t('dd.paid_multi')
  return several(g) ? `${kind} · ${t('dd.tap_more')}` : kind
}
function confirmSheet() {
  if (!sheet.item || missing.value) return
  const l = { item_id: sheet.item.id, option_ids: [...sheet.chosen], note_tags: [...sheet.tags], note: sentNote(sheet.text) }
  if (sheet.editing) {
    const old = round.lines.find(x => x.key === sheet.editing)
    if (old) round.lines.splice(round.lines.indexOf(old), 1)
  }
  addLine(l, sheet.qty)
  sheet.item = null
}
function removeEditing() {
  const old = round.lines.find(x => x.key === sheet.editing)
  if (old) round.lines.splice(round.lines.indexOf(old), 1)
  sheet.item = null
}
const minFrom = (it: Item) => it.groups.some(g => g.min_select > 0 && g.options.some(o => o.price_delta > 0))

// "one more" from the bill
// "one more": only what is still on sale, or sold anyway when asked (F02-40)
onMounted(() => {
  const it = props.again && items.value.get(props.again.item_id)
  if (props.again && it && forceOK(it)) addLine(props.again)
})

// ---- by code: a keypad of the letters and digits the menu's codes use ----
const codeOpen = ref(false)
const code = ref('')
const codeKeys = computed(() => {
  const letters = new Set<string>()
  for (const it of items.value.values()) for (const ch of (it.code ?? '').toUpperCase()) if (/[A-Z]/.test(ch)) letters.add(ch)
  return [...[...letters].sort(), '1', '2', '3', '4', '5', '6', '7', '8', '9', '0']
})
const codeHits = computed(() => {
  const q = code.value.toUpperCase()
  if (!q) return []
  return [...items.value.values()].filter(i => (i.code ?? '').toUpperCase().startsWith(q))
    .sort((a, b) => (a.code ?? '').length - (b.code ?? '').length).slice(0, 8)
})
function pickCode(it: Item) { codeOpen.value = false; code.value = ''; tapDish(it) }

// ---- sending ----
const busy = ref(false)
const error = ref('')
// every try of a round goes with round.key: a new one is kept there first,
// so pressing again after a lost answer finds the first (review 5b80f72 F02-3)
async function send(expected = round.expect ?? total.value, key = round.key) {
  if (busy.value || !count.value) return
  busy.value = true; error.value = ''
  // the round as the waiter saw it: the desk's live refresh can bring this
  // round into the bill before the answer comes, and count it a round too many
  const no = roundNo.value
  try {
    const b = await post<Bill>(`/merchant/table-sessions/${props.bill.session_id}/batches`, {
      items: round.lines.map(l => ({ item_id: l.item_id, qty: l.qty, option_ids: l.option_ids, note: l.note, note_tag_ids: l.note_tags })),
      expected_total: expected, round_tags: round.tags, hand_tags: roundWritten.value, force_stock: !!round.force,
    }, { 'Idempotency-Key': key })
    reset()
    void loadStaffMemory() // what was written just now is a tap away next time
    changed.value = null; cartOpen.value = false
    emit('sent', b, no)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') changed.value = Number(e.details?.total ?? 0)
    else if (e instanceof ApiError && e.code === 'ITEM_UNAVAILABLE' && !round.force && can('menu.soldout') && confirm(t('kc.force.again'))) {
      // something just sold out by its stock: sold anyway, asked once
      round.force = true; round.key = newKey(); busy.value = false
      return send(expected)
    } else error.value = e instanceof ApiError && e.status === 0 ? t('submit_failed') : (e as Error).message
  }
  busy.value = false
}
function sendNew() {
  if (changed.value === null) return
  round.key = newKey(); round.expect = changed.value
  void send()
}
function cancel() {
  if (count.value && !confirm(t('dd.discard'))) return
  reset()
  emit('back')
}
const cartOpen = ref(false)
</script>

<template>
  <div class="dd-order">
    <div class="dd-top">
      <button class="dd-back" data-testid="dd-back" @click="emit('back')"><span class="rtl-flip">‹</span> {{ t('dd.back_tables') }}</button>
      <span class="dd-chip">{{ bill.table_name }}<small>{{ t('dd.guests_n', { n: bill.guests }) }}<template v-if="!phone"> · {{ sinceText(bill.opened_at, now) }}</template></small></span>
      <span class="dd-pill">{{ t('dd.round_n', { n: roundNo }) }}</span>
      <span class="sp"></span>
      <template v-if="!phone">
        <button class="dd-topbtn" data-testid="dd-to-bill" @click="emit('bill')">{{ t('dd.bill') }}</button>
        <button class="dd-topbtn" @click="emit('move')">{{ t('dd.move') }}</button>
        <button class="dd-topbtn" @click="emit('guests')">{{ t('dd.guests_btn') }}</button>
      </template>
      <button v-if="!bill.order.items.length" class="dd-topbtn" data-testid="dd-release-top" @click="emit('release')">{{ t('dd.release') }}</button>
      <button v-else class="dd-topbtn" data-testid="dd-to-bill" @click="emit('bill')">{{ m(bill.order.totals.total) }}</button>
    </div>
    <div class="dd-obody">
      <nav class="dd-cats">
        <button v-for="c in cats" :key="c.id" :class="{ on: c.id === catId }" :data-testid="`dd-cat-${c.id === -1 ? 'top' : c.id}`" @click="catId = c.id">
          {{ mn(c) }}<i v-if="catCount(c)">{{ catCount(c) }}</i></button>
      </nav>
      <section class="dd-dishes">
        <div class="dd-dbar"><span class="muted small">{{ mn(cats.find(c => c.id === catId) ?? { name: '' }) }}</span><span class="sp"></span>
          <button v-if="codeKeys.length > 10" class="dd-ch sm" data-testid="dd-by-code" @click="codeOpen = true">{{ t('dd.by_code') }}</button></div>
        <div v-if="!shownItems.length" class="dd-empty">{{ t('dd.no_items') }}</div>
        <!-- a phone: a list -->
        <div v-if="phone" class="dd-plist">
          <div v-for="it in shownItems" :key="it.id" class="dd-pi" :class="{ out: it.sold_out }" :data-testid="`dd-dish-${it.id}`">
            <img v-small="160" v-if="photos && it.image_url" class="th" :src="it.image_url" alt="" loading="lazy" /><span v-else-if="photos" class="th none">{{ mn(it).slice(0, 2) }}</span>
            <div class="tx"><div><span v-if="it.code" class="code">{{ it.code }}</span> <b>{{ mn(it) }}</b></div>
              <div class="pr">{{ minFrom(it) ? t('dd.from_price', { p: m(it.price) }) : m(it.price) }}
                <span v-if="it.groups.length" class="mk">{{ t('dd.spec') }}</span><span v-if="hasTags(it)" class="mk">{{ t('dd.notes') }}</span></div></div>
            <button v-if="mayForce(it)" class="dd-sel r" :data-testid="`dd-force-${it.id}`" @click="tapDish(it)">{{ t('kc.force.tag') }}<b v-if="qtyOf(it)">{{ qtyOf(it) }}</b></button>
            <span v-else-if="it.sold_out" class="muted small r">{{ t('sold_out') }}</span>
            <button v-else-if="needsSheet(it)" class="dd-sel r" :data-testid="`dd-add-${it.id}`" @click="openSheet(it)">{{ it.groups.length ? t('dd.spec') : t('dd.notes') }}<b v-if="qtyOf(it)">{{ qtyOf(it) }}</b></button>
            <span v-else class="dd-stp r"><button v-if="qtyOf(it)" @click="less(it)">−</button>
              <b v-if="qtyOf(it)">{{ qtyOf(it) }}</b><button class="f" :data-testid="`dd-add-${it.id}`" @click="tapDish(it)">＋</button></span>
          </div>
        </div>
        <!-- a tablet or a computer: tiles -->
        <div v-else class="dd-dgrid">
          <button v-for="it in shownItems" :key="it.id" class="dd-dt" :class="{ on: qtyOf(it), out: it.sold_out, nopic: !photos }" :data-testid="`dd-dish-${it.id}`" @click="tapDish(it)">
            <span v-if="qtyOf(it)" class="n">{{ qtyOf(it) }}</span>
            <span v-if="photos" class="pic" :class="{ none: !it.image_url }" :style="it.image_url ? { backgroundImage: `url(${it.image_url})` } : {}"><i v-if="!it.image_url">{{ mn(it).slice(0, 2) }}</i></span>
            <span v-if="it.code" class="code">{{ it.code }}</span>
            <span class="tx"><b class="nm">{{ mn(it) }}</b>
              <span class="ft"><span class="pr">{{ minFrom(it) ? t('dd.from_price', { p: m(it.price) }) : m(it.price) }}</span>
                <span v-if="it.groups.length" class="mk">{{ t('dd.spec') }}</span><span v-if="hasTags(it)" class="mk">{{ t('dd.notes') }}</span>
                <span v-if="it.sold_out" class="so">{{ mayForce(it) ? t('kc.force.tag') : t('sold_out') }}</span>
                <span v-else-if="it.left != null && it.left <= 5" class="left">{{ t('dd.left', { n: it.left }) }}</span></span></span>
          </button>
        </div>
      </section>

      <!-- this round: beside the dishes, or a sheet from the bottom bar on a phone -->
      <aside v-if="!phone || cartOpen" class="dd-cart" :class="{ sheet: phone }" data-testid="dd-round">
        <div class="chd"><h3>{{ t('dd.this_round') }}</h3><span class="muted small">{{ t('dd.not_sent') }}</span><span v-if="round.force" class="mk kc-force" data-testid="dd-forced">{{ t('kc.force.on') }}</span><span class="sp"></span>
          <button v-if="count" class="lnk" @click="round.lines = []; round.force = false">{{ t('dd.clear') }}</button>
          <button v-if="phone" class="lnk" @click="cartOpen = false">✕</button></div>
        <div class="lines">
          <div v-if="!round.lines.length" class="muted dd-empty sm">{{ t('dd.empty_round') }}</div>
          <div v-for="l in round.lines" :key="l.key" class="dd-ln" :class="{ on: l.key === sel }" data-testid="dd-line" @click="editLine(l)">
            <img v-small="64" v-if="photos && items.get(l.item_id)?.image_url" class="th" :src="items.get(l.item_id)!.image_url" alt="" />
            <div class="lt"><b>{{ items.get(l.item_id) ? mn(items.get(l.item_id)!) : '—' }}</b>
              <ItemRows :rows="lineRows(l)" />
              <button data-help="dd-note" v-if="!lineHasNote(l)" class="dd-lnote" data-testid="dd-line-note" @click.stop="editLine(l, true)">{{ t('dd.line_note') }}</button></div>
            <div class="lp">{{ m(unit(l) * l.qty) }}
              <span class="dd-stp s" @click.stop><button @click="setQty(l, -1)">−</button><b>{{ l.qty }}</b><button class="f" @click="setQty(l, 1)">＋</button></span></div>
          </div>
        </div>
        <div class="whole"><div class="wl">{{ t('dd.round_tags') }} <small>{{ t('dd.round_hint') }}</small></div>
          <div class="dd-chs sm"><button v-for="x in roundTags" :key="x" class="dd-ch" :class="{ on: round.tags.includes(x) }" data-testid="dd-round-tag" @click="toggleRound(x)">{{ x }}</button>
            <button v-for="x in roundWritten" :key="'w' + x" class="dd-ch on" data-testid="dd-round-written" @click="toggleRound(x)">{{ x }} ✕</button>
            <template v-if="roundMine.length && round.tags.length < MAX_ROUND_TAGS"><i class="dd-br"></i><span class="dd-mine-k">{{ t('nm.round_mine') }}</span>
              <button v-for="x in roundMine" :key="'m' + x" class="dd-ch mine" data-testid="dd-round-mine" @click="toggleRound(x)">{{ x }}</button></template>
            <button v-if="!roundWrite.open && round.tags.length < MAX_ROUND_TAGS" class="dd-ch add" data-testid="dd-round-write" @click="roundWrite.open = true">{{ t('dd.round_write') }}</button>
            <span v-else-if="roundWrite.open" class="dd-write"><input v-model="roundWrite.text" maxlength="20" :placeholder="t('dd.round_write_ph')" @keydown.enter.prevent="addRoundWritten" />
              <button class="dd-ch on sm" @click="addRoundWritten">{{ t('dd.write_add') }}</button></span></div></div>
        <button v-if="sent.n" class="sent" @click="emit('bill')">{{ t('dd.sent_summary', { r: roundNo - 1, n: sent.n, amt: m(sent.amt) }) }}<span class="sp"></span>{{ t('dd.view') }}</button>
        <div class="cfoot">
          <div v-if="error" class="banner bad small">{{ error }}</div>
          <div v-if="changed !== null" class="banner warn small">{{ t('dd.price_changed', { amt: m(changed) }) }}
            <button class="dd-ch on sm" data-testid="dd-send-new" @click="sendNew">{{ t('dd.send_new') }}</button></div>
          <div class="tt"><span>{{ t('dd.round_total', { n: count }) }}</span><b>{{ m(total) }}</b></div>
          <div class="row2"><button class="dd-big ghost" @click="cancel">{{ t('dd.cancel') }}</button>
            <button data-help="dd-send" class="dd-big" :disabled="!count || busy" data-testid="dd-send" @click="send()">{{ t('dd.send', { n: count }) }}</button></div>
        </div>
      </aside>
    </div>
    <div v-if="phone && !cartOpen" class="dd-pbar">
      <button class="l" data-testid="dd-open-round" @click="cartOpen = true">{{ t('dd.this_round') }} <span class="n">{{ count }}</span><b>{{ m(total) }}</b></button>
      <button data-help="dd-send" class="go" :disabled="!count || busy" data-testid="dd-send-bar" @click="send()">{{ t('send_to_kitchen') }}</button>
    </div>

    <!-- options and flavour notes of one dish -->
    <div v-if="sheet.item" class="dd-mask" :class="{ bottom: phone }" @click.self="sheet.item = null">
      <div class="dd-modal wide dish" data-testid="dd-sheet">
        <div v-if="photos && sheet.item.image_url" class="mpic" :style="{ backgroundImage: `url(${sheet.item.image_url})` }"></div>
        <div class="mh"><span v-if="sheet.item.code" class="code">{{ sheet.item.code }}</span><h3>{{ mn(sheet.item) }}</h3>
          <span class="price">{{ minFrom(sheet.item) ? t('dd.from_price', { p: m(sheet.item.price) }) : m(sheet.item.price) }}</span>
          <button class="x" @click="sheet.item = null">✕</button>
          <ItemRows v-if="sheetRows.length" class="msum" :rows="sheetRows" data-testid="dd-sheet-sum" /></div>
        <div class="mb">
          <template v-for="b in sheetBlocks" :key="b.kind + (b.kind === 'group' ? b.group.id : b.notes.id)">
            <div v-if="b.kind === 'group'" class="grp" :class="{ miss: missing?.id === b.group.id }">
              <div class="dd-lbl">{{ mn(b.group) }} <span v-if="b.group.min_select > 0" class="req">{{ t('dd.required') }}</span><small>{{ groupHint(b.group) }}</small></div>
              <div class="dd-chs">
                <template v-for="o in b.group.options" :key="o.id">
                  <button class="dd-ch" :class="{ on: sheet.chosen.includes(o.id) }" :disabled="o.sold_out && !mayForce(o)" data-testid="dd-opt" @click="toggleOpt(b.group, o.id)">
                    <i v-if="o.code" class="dd-ocode">{{ o.code }}</i>{{ mn(o) }}<b v-if="portions(o.id) > 1"> ×{{ portions(o.id) }}</b><small v-if="o.extra_min">{{ minsOf(o.extra_min) }}</small><small v-if="o.price_delta">+{{ m(o.price_delta) }}</small><small v-if="o.sold_out">{{ mayForce(o) ? t('kc.force.tag') : t('sold_out') }}</small></button>
                  <button v-if="several(b.group) && portions(o.id)" class="dd-ch sm" :aria-label="t('ax.less', { name: mn(o) })" data-testid="dd-opt-less" @click="lessOpt(o.id)">−</button>
                </template>
              </div>
            </div>
            <div v-else-if="b.kind === 'tags'" class="grp notes" :class="{ miss: missing?.id === b.notes.id }">
              <NotePicker v-model="sheet.tags" :groups="[b.notes]" />
            </div>
            <div v-else class="grp notes" data-testid="dd-item-note">
              <div class="dd-lbl">{{ mn(b.notes) }} <small>{{ t('dd.note_hint') }}</small></div>
              <NotePicker v-if="b.notes.tags.length" v-model="sheet.tags" :groups="[b.notes]" bare :filter="typedDone ? typing : ''" :hit="tagHit?.id" />
              <NoteMemoryChips v-model="sheet.text" class="dd-usual" size="lg" manage :mine="mine" :store="usual" :max="noteMax" :filter="typedDone ? typing : ''"
                @manage="memOpen = true" />
              <label class="dd-notebox" :class="{ has: sheet.text }">
                <input v-model="sheet.text" :maxlength="noteMax" :placeholder="b.notes.placeholder || t('dd.note_ph')" data-testid="dd-note-in" @keydown.enter="noteEnter" @focus="noteFocus = true" @blur="noteFocus = false" />
                <button v-if="sheet.text" type="button" class="clr" :aria-label="t('dd.clear')" @click.prevent="sheet.text = ''">✕</button>
                <span class="cnt">{{ sheet.text.length }}/{{ noteMax }}</span></label>
              <div v-if="tagHit" class="dd-notehint">{{ t('dd.note_enter', { s: mn(tagHit) }) }}</div>
              <div v-if="sheet.qty > 1 && hasNote" class="dd-notehint qty">{{ t('dd.qty_note', { n: sheet.qty }) }}</div>
            </div>
          </template>
        </div>
        <div class="mf">
          <span class="dd-stp big"><button @click="sheet.qty = Math.max(1, sheet.qty - 1)">−</button><b>{{ sheet.qty }}</b><button class="f" @click="sheet.qty = Math.min(99, sheet.qty + 1)">＋</button></span>
          <span class="sp"></span>
          <button v-if="sheet.editing" class="dd-big ghost sm" @click="removeEditing">{{ t('dd.remove') }}</button>
          <button class="dd-big" :disabled="!!missing" data-testid="dd-sheet-add" @click="confirmSheet">
            {{ missing ? t('dd.choose_first', { g: mn(missing) }) : t(sheet.editing ? 'dd.update_round' : 'dd.add_round', { amt: m(sheetUnit * sheet.qty) }) }}</button>
        </div>
      </div>
    </div>

    <!-- by code -->
    <div v-if="codeOpen" class="dd-mask" @click.self="codeOpen = false">
      <div class="dd-modal" data-testid="dd-code">
        <div class="mh"><h3>{{ t('dd.by_code') }}</h3><span class="muted small">{{ t('dd.code_hint') }}</span><button class="x" @click="codeOpen = false">✕</button></div>
        <div class="mb">
          <div class="dd-codeq">{{ code || '—' }}</div>
          <div class="dd-keys code"><button v-for="k in codeKeys" :key="k" @click="code += k">{{ k }}</button><button @click="code = code.slice(0, -1)">⌫</button></div>
          <div class="dd-chs" style="margin-top:12px"><button v-for="it in codeHits" :key="it.id" class="dd-ch" :disabled="it.sold_out && !mayForce(it)" @click="pickCode(it)"><b>{{ it.code }}</b>&nbsp;{{ mn(it) }}</button></div>
        </div>
      </div>
    </div>

    <!-- this staff member's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md §7) -->
    <NoteMemoryManage v-if="memOpen" :title="t('nm.title_staff')" :sub="t('nm.sub_staff')" :foot="t('nm.foot_staff')" :sections="memList"
      :item-name="sheet.item ? mn(sheet.item) : ''" :bottom="phone" @close="memOpen = false" @forget="forgetStaffNote" />
  </div>
</template>
