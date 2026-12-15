<script setup lang="ts">
// Menu, cart and "send to kitchen" for one table. Shared by the scanned phone,
// the table tablet and the staff desk; the parent decides where the batch goes.
import { cartTags, hasChoices } from '../notes'
import { fromCart } from '../extras'
import ChoiceSheet from './ChoiceSheet.vue'
import NotePicker from './NotePicker.vue'
import { computed, reactive, ref, watch } from 'vue'
import { newKey } from '../api'
import { keepGet, keepSet } from '../keep'
import { linePrice, type CartLine } from '../cart'
import { money, pick, t, mn } from '../i18n'
import type { BatchLine, Category, Item, NoteGroup } from '../types'
import MenuList from './MenuList.vue'

const props = defineProps<{ categories: Category[]; currency: string; busy: boolean; storageKey: string; layout: string
  // what an item comes with (买赠), as a short label
  dealOf?: (it: Item) => string
  // the store's notes for the whole order offered at the table (整单备注)
  orderNotes?: NoteGroup[] }>()
const emit = defineEmits<{ submit: [lines: BatchLine[], expectedTotal: number, key: string, noteTagIds: number[]] }>()

// The cart and its idempotency key survive a reload, so a batch whose answer
// was lost can be sent again under the same key. Any edit makes a new key.
interface Saved { lines: CartLine[]; key: string; tags: number[] }
function restore(): Saved {
  try {
    const v = JSON.parse(keepGet(props.storageKey, 'session') || 'null')
    if (v && Array.isArray(v.lines) && typeof v.key === 'string') return { ...v, tags: Array.isArray(v.tags) ? v.tags : [] }
  } catch { /* ignore */ }
  return { lines: [], key: newKey(), tags: [] }
}
const state = reactive<Saved>(restore())
watch(() => [state.lines, state.tags], () => { state.key = newKey() }, { deep: true })
// picks of notes for the whole order still offered
const tagIds = computed(() => {
  const live = new Set((props.orderNotes ?? []).flatMap(n => n.tags.map(x => x.id)))
  return state.tags.filter(id => live.has(id))
})
// storage turned off or full: the cart is not kept, the page goes on (review 5b80f72 F02-26)
watch(state, s => keepSet(props.storageKey, JSON.stringify(s), 'session'), { deep: true })

// Dishes the store does not offer at the table are left out.
const cats = computed(() => props.categories.map(c => ({ ...c, items: c.items.filter(i => i.dine_in_available !== false) })))
const items = computed(() => new Map(cats.value.flatMap(c => c.items).map(i => [i.id, i])))
const count = computed(() => state.lines.reduce((n, l) => n + l.qty, 0))
const total = computed(() => state.lines.reduce((s, l) => s + (linePrice(l, items.value) ?? 0) * l.qty, 0))
const bad = (l: CartLine) => { const it = items.value.get(l.item_id); return !it || it.sold_out || linePrice(l, items.value) === null }
const hasBad = computed(() => state.lines.some(bad))
const review = ref(false)

const sheetItem = ref<Item | null>(null)

function add(it: Item, optionIds: number[], qty: number, note: string, tags: number[] = []) {
  const ids = [...optionIds].sort((a, b) => a - b)
  const key = `${it.id}:${ids.join(',')}:${[...tags].sort((a, b) => a - b).join(',')}:${note.trim()}`
  const ex = state.lines.find(l => l.key === key)
  if (ex) ex.qty = Math.min(99, ex.qty + qty)
  else state.lines.push({ key, item_id: it.id, qty, option_ids: ids, note: note.trim(), basket: 1, note_tags: [...tags] })
}
function open(it: Item) {
  if (it.sold_out) return
  if (!hasChoices(it)) { add(it, [], 1, ''); return }
  sheetItem.value = it
}
function addFromSheet(ids: number[], qty: number, note: string, tags: number[]) {
  add(sheetItem.value!, ids, qty, note, tags)
  sheetItem.value = null
}
function optionNames(l: CartLine) {
  const ex = fromCart(items.value.get(l.item_id), l.option_ids)
  return [...ex.specs, ...ex.adds.flatMap(r => r.items.map(x => x.name))].join(' · ')
}
function changeQty(i: number, d: number) {
  const l = state.lines[i]
  l.qty = Math.min(99, l.qty + d)
  if (l.qty <= 0) state.lines.splice(i, 1)
  if (state.lines.length === 0) review.value = false
}
const qtyOf = (it: Item) => state.lines.filter(l => l.item_id === it.id).reduce((n, l) => n + l.qty, 0)

function send() {
  if (props.busy || hasBad.value || count.value === 0) return
  emit('submit', state.lines.map(l => ({ item_id: l.item_id, qty: l.qty, option_ids: l.option_ids, note: l.note, note_tag_ids: l.note_tags ?? [] })), total.value, state.key,
    tagIds.value)
}
// Called by the parent once the server has confirmed the batch.
function clear() { state.lines = []; state.tags = []; review.value = false }
defineExpose({ clear, count })
</script>

<template>
  <div>
    <MenuList :categories="cats" :currency="currency" :layout="layout" :can-order="it => !it.sold_out" :qty-of="qtyOf" :deal-of="dealOf"
      @add="open" @dec="it => changeQty(state.lines.findIndex(l => l.item_id === it.id), -1)" />

    <div class="dbar" v-if="count > 0">
      <button class="btn" @click="review = true">{{ t('cart') }} · {{ count }}</button>
      <span class="price bold grow right">{{ money(total, currency) }}</span>
      <button class="btn primary" @click="review = true">{{ t('send_to_kitchen') }}</button>
    </div>

    <ChoiceSheet v-if="sheetItem" :item="sheetItem" :currency="currency" @add="addFromSheet" @close="sheetItem = null" />

    <div class="sheet-mask" v-if="review" @click.self="review = false">
      <div class="sheet">
        <div class="sheet-head row between"><h2>{{ t('this_round') }}</h2><button class="btn link" @click="clear">{{ t('clear') }}</button></div>
        <div class="sheet-body stack">
          <div v-for="(l, i) in state.lines" :key="l.key" class="row top between">
            <div class="grow">
              <div class="bold">{{ items.get(l.item_id) ? mn(items.get(l.item_id)!) : '—' }}</div>
              <div class="muted small" v-if="optionNames(l)">{{ optionNames(l) }}</div>
              <div class="note-line" v-if="l.note || l.note_tags?.length">{{ [...cartTags(items.get(l.item_id), l.note_tags), l.note].filter(Boolean).join(' · ') }}</div>
              <div v-if="bad(l)" class="small" style="color:var(--bad)">{{ t('unavailable') }}</div>
              <div v-else class="price small">{{ money(linePrice(l, items)! * l.qty, currency) }}</div>
            </div>
            <span class="stepper"><button @click="changeQty(i, -1)">−</button><span>{{ l.qty }}</span><button class="fill" @click="changeQty(i, 1)">+</button></span>
          </div>
          <div v-if="orderNotes?.length" class="dm-notes" data-testid="dine-order-notes">
            <NotePicker :groups="orderNotes" :model-value="tagIds" @update:model-value="state.tags = $event" />
          </div>
          <slot name="notice" />
        </div>
        <div class="sheet-foot row between">
          <span>{{ t('subtotal') }} <b class="price">{{ money(total, currency) }}</b></span>
          <button class="btn primary" data-test="send-batch" :disabled="busy || hasBad" @click="send">{{ busy ? t('placing') : t('confirm_send') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dm-notes { border-top: 1px solid var(--line); padding-top: 10px; }
.dbar { position: sticky; bottom: 0; display: flex; align-items: center; gap: 10px; padding: 12px 14px calc(12px + env(safe-area-inset-bottom));
  background: #fff; border-top: 1px solid var(--line); z-index: 20; }
</style>
