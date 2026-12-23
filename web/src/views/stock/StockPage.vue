<script setup lang="ts">
// A stock document written on a computer as a whole page, not a dialog
// (docs/INVENTORY_FORM_DESIGN.md §14.2, 效果图 17): ← back, the grid or the
// cards, sending with Ctrl+Enter on top; a note when a draft was kept on
// this computer; the head's fields; the grid and its totals; on the right
// what to look at before sending (a click goes to the cell) and the row's
// stock item: in stock, its usual level, on the way, its last three prices.
// The form gives what goes in each part; the testids are the form's own
// (prefix-close, prefix-mode-cards, prefix-post, prefix-error, prefix-print).
// It goes straight under <body>, so that it prints on A4 alone (Q29): the
// head, the grid without its empty rows, the totals, the lines to sign;
// not the buttons, the right column or what to look at.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { money, t } from '../../i18n'
import { haveOf, MILLI, qtyNum, type StockItem, unitLabel } from '../../stock'
import type { ItemBuying } from '../../stockGridMore'
import '../../stockGridMore'
import { parOf } from '../../stockTemplates'
import { storeDay } from '../../storeDay'
import '../../stockReceipts'

export interface Watch { i: number; col: string; text: string; kind: string }
defineOptions({ inheritAttrs: false })

const props = defineProps<{
  test: string; prefix: string; title: string; no?: string
  send?: string; busy?: boolean; error?: string
  // a draft kept on this computer (when), what it is done with
  keptAt?: number | null; drafts?: boolean
  // what to look at; the row and its stock item, its unit (name, so many of the base unit)
  watch?: Watch[]; row?: number; item?: StockItem | null; unit?: { name: string; factor: number } | null
  // the store's clock (its days, review 5b80f72 F05b-5)
  buying?: ItemBuying | null; cur: string; tz?: string
  // the document done: what came of it instead of the form
  done?: boolean
  // who signs the printed paper (送货人, 收货人, 经手人 by default)
  signs?: string[]
}>()
const emit = defineEmits<{ close: []; cards: []; send: []; draftOn: []; draftDrop: []; goto: [number, string] }>()
// units in the reader's language, as the grid shows them (review 5b80f72 F05b-16)
const inUnit = (milli: number) => props.unit ? qtyNum(Math.round(milli * MILLI / (props.unit.factor || MILLI))) + ' ' + unitLabel(props.unit.name)
  : qtyNum(milli) + ' ' + unitLabel(props.item?.unit ?? '')
const base = (milli?: number | null) => milli == null ? '—' : qtyNum(milli) + ' ' + unitLabel(props.item?.unit ?? '')
const draftTime = (at: number) => new Date(at).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
// printed on A4: when it was printed goes on the paper
const printedAt = ref('')
const stamp = () => { printedAt.value = new Date().toLocaleString([], { year: 'numeric', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) }
stamp()
function print() { stamp(); setTimeout(() => window.print(), 50) }
const signers = () => props.signs ?? [t('kc.gd.sign.deliver'), t('kc.gd.sign.receive'), t('kc.gd.sign.handle')]
// Ctrl+Enter sends from anywhere on the page (the grid's own comes first)
function onKey(e: KeyboardEvent) {
  if (!(e.ctrlKey || e.metaKey) || e.key !== 'Enter' || e.defaultPrevented) return
  if (!props.send || props.done || props.busy) return
  if (document.querySelector('.rpage .sheet-mask')) return
  e.preventDefault()
  trySend()
}
// a sum that makes no number is still in a cell of the grid (it is marked
// there): it is put right first, the document is not sent with the number
// the cell had before it (review 5b80f72 F05b-20). Only such a cell
// (data-stuck): "bad" is also how a column paints a cell that is fine to
// send, a rejected quantity or more than is in stock (review 21f1e0c
// F05a+F05b-1).
function trySend() {
  const x = document.querySelector<HTMLElement>('.rpage .sgrid td[data-stuck] input')
  if (x) { x.focus(); return }
  emit('send')
}
onMounted(() => { window.addEventListener('keydown', onKey); window.addEventListener('beforeprint', stamp) })
onBeforeUnmount(() => { window.removeEventListener('keydown', onKey); window.removeEventListener('beforeprint', stamp) })
</script>

<template>
  <Teleport to="body">
  <div v-bind="$attrs" class="rpage" :data-testid="test" data-mode="grid">
    <header class="rp-head">
      <div class="rp-title">
        <button type="button" class="btn small" :data-testid="prefix + '-close'" @click="emit('close')">← {{ t('kc.gd.back') }}</button>
        <h2>{{ title }}</h2><span v-if="no" class="ox-code">{{ no }}</span><slot name="title" />
      </div>
      <div class="rp-acts">
        <span class="seg"><button type="button" class="on">{{ t('kc.gd.table') }}</button><button type="button" :data-testid="prefix + '-mode-cards'"
          @click="emit('cards')">{{ t('kc.gd.cards') }}</button></span>
        <slot name="acts" />
        <button v-if="!done" type="button" class="btn" :data-testid="prefix + '-print'" @click="print">{{ t('kc.gd.print') }}</button>
        <button v-if="send && !done" type="button" class="btn primary" :disabled="busy" :data-testid="prefix + '-post'" @click="trySend">
          {{ send }} <kbd>Ctrl+Enter</kbd></button>
      </div>
    </header>
    <div v-if="error" class="banner bad" :data-testid="prefix + '-error'">{{ error }}</div>
    <div v-if="keptAt" class="banner info rp-draft" data-testid="grid-draft"><span>{{ t('kc.gm.draft', { time: draftTime(keptAt) }) }}</span>
      <button type="button" class="btn small primary" data-testid="grid-draft-on" @click="emit('draftOn')">{{ t('kc.gm.draft_on') }}</button>
      <button type="button" class="btn small" data-testid="grid-draft-drop" @click="emit('draftDrop')">{{ t('kc.gm.draft_drop') }}</button></div>
    <slot v-if="done" name="done" />
    <template v-else>
      <section v-if="$slots.fields" class="rp-fields"><slot name="fields" /></section>
      <div class="rp-body">
        <div class="rp-main"><slot /></div>
        <aside class="rp-side">
          <slot name="side-top" />
          <section v-if="watch" class="card" data-testid="grid-watch"><b>{{ t('kc.gd.watch') }}</b>
            <button v-for="(w, k) in watch" :key="k" type="button" class="wline" :class="w.kind" data-testid="grid-watch-item" :data-row="w.i"
              @click="w.i >= 0 && emit('goto', w.i, w.col)">{{ w.text }}</button>
            <span v-if="!watch.length" class="small muted">{{ t('kc.gd.w.none') }}</span></section>
          <slot name="side" />
          <section v-if="item" class="card" data-testid="grid-row-info"><b>{{ t('kc.gd.row', { n: (row ?? 0) + 1 }) }} · {{ item.name }}</b>
            <div class="kv small"><span class="muted">{{ t('kc.gd.r.have') }}</span><span>{{ item.level ? base(haveOf(item.level)) : '—' }}</span></div>
            <div v-if="parOf(item)" class="kv small" data-testid="grid-row-par"><span class="muted">{{ t('kc.gd.r.par') }}</span><span>{{ base(parOf(item)) }}</span></div>
            <slot name="row" />
            <div v-if="buying?.on_way" class="kv small" data-testid="grid-row-way"><span class="muted">{{ t('kc.gm.r.way') }}</span>
              <span>{{ inUnit(buying.on_way) }}</span></div>
            <div v-if="buying?.prices.length" class="prices small" data-testid="grid-row-prices"><span class="muted">{{ t('kc.gm.r.prices') }}</span>
              <span v-for="p in buying.prices" :key="p.doc_no" class="pr">{{ money(p.price, cur) }} / {{ unitLabel(p.unit_name) }}
                <span class="muted">· {{ storeDay(p.at, tz).slice(5) }}{{ p.supplier ? ' · ' + p.supplier : '' }}</span></span></div>
            <slot name="row-end" />
          </section>
          <p class="small muted keys">{{ t('kc.gd.keys') }}<br />{{ t('kc.gm.keys') }}<template v-if="drafts"><br />{{ t('kc.gm.draft_kept') }}</template></p>
        </aside>
      </div>
      <!-- only on paper -->
      <div class="rp-sign" data-testid="grid-signs"><span v-for="x in signers()" :key="x">{{ x }}</span></div>
      <p class="rp-printed">{{ t('kc.gd.printed', { time: printedAt }) }}</p>
    </template>
    <slot name="after" />
  </div>
  </Teleport>
</template>

<style>
/* not scoped: the parts the form puts in are laid out here too */
.rpage { position: fixed; inset: 0; z-index: 60; background: #f7f4ee; overflow: auto; padding: 14px 20px 40px; display: grid; gap: 12px;
  align-content: start; }
.rpage .rp-sign, .rpage .rp-printed { display: none; }
@media print {
  @page { size: A4; margin: 12mm; }
  body > *:not(.rpage) { display: none !important; }
  .rpage { position: static; overflow: visible; background: #fff; padding: 0; gap: 8px; }
  .rpage .rp-acts, .rpage .rp-side, .rpage .rp-sum, .rpage .rp-draft, .rpage > .banner, .rpage .rp-title > button, .rpage .sheet-mask { display: none !important; }
  .rpage .rp-body { display: block; }
  .rpage .rp-main > :not(.sgrid-wrap):not(.rp-keep) { display: none; }
  .rpage .rp-fields { border: 0; padding: 0; }
  .rpage input, .rpage select, .rpage textarea { border: 0 !important; background: none !important; appearance: none; -webkit-appearance: none;
    box-shadow: none !important; padding-inline: 0 !important; color: #000 !important; }
  .rpage input::placeholder { color: transparent; }
  .rpage .sgrid th, .rpage .sgrid tfoot td { position: static; }
  .rpage .sgrid tr.blank, .rpage .sgrid .rs { display: none; }
  .rpage .sgrid .colbtn { visibility: hidden; }
  .rpage .sgrid tr.cur td.rn { background: none; color: inherit; }
  .rpage .sgrid td.warn, .rpage .sgrid td.bad, .rpage .sgrid td.ro { background: none; }
  .rpage .rp-sign { display: flex; gap: 28px; margin-top: 36px; }
  .rpage .rp-sign span { flex: 1; border-bottom: 1px solid #333; padding-bottom: 22px; font-size: 12px; }
  .rpage .rp-printed { display: block; margin: 6px 0 0; font-size: 11px; color: #555; }
}
.rpage .rp-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.rpage .rp-title { display: flex; align-items: center; gap: 10px; }
.rpage .rp-title h2 { margin: 0; font-size: 18px; }
.rpage .rp-acts { display: flex; align-items: center; gap: 10px; }
.rpage .rp-acts kbd { font-size: 11px; opacity: .8; margin-inline-start: 4px; }
.rpage .rp-acts .seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; padding: 0; }
.rpage .rp-acts .seg button { border: 0; background: transparent; color: var(--ink); padding: 5px 12px; border-radius: 0; cursor: pointer; font: inherit; }
.rpage .rp-acts .seg button.on { background: #c8102e; color: #fff; }
.rpage .rp-fields { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 8px 14px; background: #fff; border: 1px solid var(--line);
  border-radius: 12px; padding: 12px 14px; }
.rpage .rp-fields .field { margin: 0; }
.rpage .rp-fields .sup { display: block; padding: 6px 0; }
.rpage .rp-fields .photos, .rpage .rp-fields .wide2 { grid-column: span 2; }
.rpage .rp-body { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 14px; align-items: start; }
.rpage .rp-main { display: grid; gap: 10px; }
.rpage .rp-sum { display: flex; align-items: center; gap: 16px; justify-content: flex-end; flex-wrap: wrap; }
.rpage .rp-sum .tools { margin-inline-end: auto; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.rpage .rp-sum .field { display: flex; align-items: center; gap: 6px; margin: 0; }
.rpage .rp-sum .field input { width: 110px; }
.rpage .rp-draft { display: flex; align-items: center; gap: 10px; }
.rpage .rp-draft span { flex: 1; }
.rpage .rp-side { display: grid; gap: 10px; position: sticky; top: 0; }
.rpage .rp-side .card { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 6px; background: #fff; }
.rpage .rp-side .keys { margin: 0; line-height: 1.6; }
.rpage .rp-side .prices { display: grid; gap: 2px; }
.rpage .kv { display: grid; grid-template-columns: minmax(80px, 30%) 1fr; gap: 8px; align-items: start; }
.rpage .wline { text-align: start; border: 0; background: transparent; padding: 3px 0; cursor: pointer; font: inherit; font-size: 13px; }
.rpage .wline.bad { color: var(--brand); }
.rpage .wline.warn { color: #a15c07; }
.rpage .wline:hover { text-decoration: underline; }
.rpage .wline.info { color: var(--muted, #666); cursor: default; }
.rpage .wline.info:hover { text-decoration: none; }
.rpage .rp-done { max-width: 640px; }
</style>
