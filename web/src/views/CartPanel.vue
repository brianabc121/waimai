<script setup lang="ts">
// What is in the cart: the baskets, their dishes and the fees. Used in the
// sheet over the cart bar and beside the menu on a computer.
import { computed, ref } from 'vue'
import { cart, linePrice, MAX_BASKETS, moveLine, setLineNote, type CartLine } from '../cart'
import { money, pick, t, mn } from '../i18n'
import type { Item, Storefront } from '../types'
import { itemNote, notePlaceholder } from '../notes'
import ItemRows from './ItemRows.vue'
import { cartRows } from '../itemWords'
import NotePicker from './NotePicker.vue'
import { giftsOf } from '../gifts'
import NoteMemoryChips from './NoteMemoryChips.vue'
import CustomerMemoryManage from './CustomerMemoryManage.vue'
import { customerMemory, loadCustomerMemory } from '../customerMemory'
import { memShown } from '../noteMemory'

// memory: a signed-in customer, offered 我常写的 when writing a line's note
// (docs/NOTE_MEMORY_DESIGN.md §6.3)
const props = defineProps<{ store: Storefront; items: Map<number, Item>; currency: string; orderable: (it: Item) => boolean; memory?: boolean }>()
const emit = defineEmits<{ empty: [] }>()

const baskets = computed(() => {
  if (!props.store.branch.baskets_enabled) return []
  const top = Math.max(cart.basket, ...cart.lines.map(l => l.basket))
  return Array.from({ length: Math.min(MAX_BASKETS, Math.max(2, top + 1)) }, (_, i) => i + 1)
})
// With baskets off everything is shown as one list.
const lines = computed(() => baskets.value.length ? cart.lines.filter(l => l.basket === cart.basket) : cart.lines)
const sum = (ls: CartLine[]) => ls.reduce((s, l) => s + (linePrice(l, props.items) ?? 0) * l.qty, 0)
const used = computed(() => new Set(cart.lines.map(l => l.basket)).size)
const bad = (l: CartLine) => { const it = props.items.get(l.item_id); return !it || !props.orderable(it) || linePrice(l, props.items) === null }
const name = (l: CartLine) => { const it = props.items.get(l.item_id); return it ? mn(it) : '—' }

function change(l: CartLine, d: number) {
  l.qty = Math.min(99, l.qty + d)
  if (l.qty <= 0) cart.lines.splice(cart.lines.indexOf(l), 1)
  if (cart.lines.length === 0) emit('empty')
}
function clear() {
  if (!confirm(t(baskets.value.length ? 'sf.clear_basket_confirm' : 'clear_confirm'))) return
  cart.lines = baskets.value.length ? cart.lines.filter(l => l.basket !== cart.basket) : []
  if (cart.lines.length === 0) { cart.basket = 1; emit('empty') }
}

// Moving: with two baskets the dish simply goes to the other one; with more, the customer picks.
const moving = ref('')
function move(l: CartLine) {
  const others = baskets.value.filter(b => b !== l.basket)
  if (others.length === 1) moveLine(l, others[0])
  else moving.value = moving.value === l.key ? '' : l.key
}
function moveTo(l: CartLine, b: number) { moving.value = ''; moveLine(l, b) }

// The item note of a line can be written here too (docs/OPTION_TEMPLATE_DESIGN.md
// §4.4): items with nothing to choose go straight into the cart.
const noting = ref<{ key: string; note: string; tags: number[] } | null>(null)
const noteOf = (l: CartLine) => itemNote(props.items.get(l.item_id))
function startNote(l: CartLine) {
  noting.value = noting.value?.key === l.key ? null : { key: l.key, note: l.note, tags: [...(l.note_tags ?? [])] }
  if (noting.value && props.memory) void loadCustomerMemory()
}
const memOf = (l: CartLine) => memShown(customerMemory.value, 'item', { itemId: l.item_id, skip: (noteOf(l)?.tags ?? []).flatMap(x => [x.name, x.name_en, mn(x)]) })
const memItem = ref<CartLine | null>(null) // 管理 open for this line's item
function saveNote(l: CartLine) {
  if (!noting.value) return
  const n = noteOf(l)
  // the tags of the line's other templates stay; the item note's are replaced
  const mine = new Set(n?.tags.map(x => x.id) ?? [])
  setLineNote(l, noting.value.note.slice(0, n?.max_chars ?? 50), [...(l.note_tags ?? []).filter(x => !mine.has(x)), ...noting.value.tags.filter(x => mine.has(x))])
  noting.value = null
}
</script>

<template>
  <div class="cartpanel">
    <div class="baskets">
      <label v-for="b in baskets" :key="b" class="bk" :data-basket="b">
        <input type="radio" name="basket" :value="b" v-model="cart.basket" /><span>{{ t('sf.basket_n', { n: b }) }}</span>
      </label>
      <span class="grow"></span>
      <button v-if="lines.length" class="plain clr" data-testid="clear-basket" @click="clear">
        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5" /></svg>
        {{ baskets.length ? t('sf.clear_basket') : t('clear') }}</button>
    </div>
    <div class="clines">
      <p v-if="!lines.length" class="muted none">{{ cart.lines.length ? t('sf.basket_empty') : t('cart_empty') }}</p>
      <div v-for="l in lines" :key="l.key" class="cline" :data-line="name(l)">
        <img v-small="64" v-if="items.get(l.item_id)?.image_url" :src="items.get(l.item_id)!.image_url" alt="" />
        <div v-else class="ph">{{ name(l).slice(0, 1) }}</div>
        <div class="grow">
          <div class="nm">{{ name(l) }}</div>
          <ItemRows :rows="cartRows(items.get(l.item_id), l.option_ids, l.note_tags, l.note, currency)" tid="cart" />
          <div v-if="noting?.key === l.key" class="cnote" data-testid="cart-note-edit">
            <NotePicker v-if="noteOf(l)?.tags.length" v-model="noting.tags" :groups="[noteOf(l)!]" />
            <NoteMemoryChips v-if="memory" v-model="noting.note" pill manage :label="t('nm.c.mine')" :mine="memOf(l)" :max="noteOf(l)?.max_chars ?? 50"
              @manage="memItem = l" />
            <input v-model="noting.note" :maxlength="noteOf(l)?.max_chars ?? 50" :placeholder="notePlaceholder(noteOf(l))" data-testid="cart-note-in" @keydown.enter.prevent="saveNote(l)" />
            <button class="btn small primary" data-testid="cart-note-save" @click="saveNote(l)">{{ t('nt.done') }}</button>
          </div>
          <div v-if="!bad(l)" v-for="g in giftsOf(store.item_gifts, items, l.item_id, orderable)" :key="g.item.id" class="cgift" data-testid="cart-gift">
            <span class="gift-tag">{{ t('gf.tag') }}</span>{{ mn(g.item) }} ×{{ g.qty * l.qty }}</div>
          <div v-if="bad(l)" class="small" style="color:var(--bad)">{{ t('unavailable') }}</div>
          <div v-else class="pr">{{ money(linePrice(l, items)!, currency) }}</div>
        </div>
        <div class="acts">
          <button v-if="!bad(l)" class="plain mv" data-testid="cart-note" @click="startNote(l)">
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4L19 9l-4-4L4 16v4zM14 6l4 4" /></svg>
            {{ noteOf(l)?.name ? mn(noteOf(l)!) : t('note') }}</button>
          <button v-if="baskets.length" class="plain mv" data-testid="move-basket" @click="move(l)">
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8h15l-3.5-3.5M20 16H5l3.5 3.5" /></svg>
            {{ t('sf.move_basket') }}</button>
          <div v-if="moving === l.key" class="targets">
            <button v-for="b in baskets.filter(x => x !== l.basket)" :key="b" class="plain" @click="moveTo(l, b)">{{ t('sf.basket_n', { n: b }) }}</button>
          </div>
          <span class="stepper"><button @click="change(l, -1)" :aria-label="t('ax.less', { name: name(l) })">−</button><span>{{ l.qty }}</span><button class="fill" @click="change(l, 1)" :aria-label="t('ax.add', { name: name(l) })">+</button></span>
        </div>
      </div>
    </div>
    <div class="fees" v-if="cart.lines.length">
      <div><span>{{ t('packaging_fee') }}</span><b>{{ money(store.branch.packaging_fee, currency) }}</b></div>
      <div v-if="baskets.length" data-testid="basket-subtotal" class="sub"><span>{{ t('sf.basket_subtotal') }}</span><b>{{ money(sum(lines), currency) }}</b></div>
      <div v-if="!baskets.length || used > 1" data-testid="cart-subtotal" class="sub"><span>{{ baskets.length ? t('sf.all_baskets') : t('subtotal') }}</span><b>{{ money(sum(cart.lines), currency) }}</b></div>
    </div>
    <CustomerMemoryManage v-if="memItem" :fields="['item', 'order']" :item-id="memItem.item_id" :item-name="name(memItem)" @close="memItem = null" />
  </div>
</template>

<style scoped>
.cartpanel { display: flex; flex-direction: column; min-height: 0; }
/* the baskets as tabs; the one being filled is outlined in red */
.baskets { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 12px 16px; border-bottom: 1px solid #f1ebe2; }
.bk { position: relative; display: inline-flex; align-items: center; cursor: pointer; font-size: 14px; }
.bk input { position: absolute; opacity: 0; pointer-events: none; }
.bk span { padding: 0 14px; line-height: 34px; border-radius: 9px; background: #f3eee7; color: var(--muted); border: 1.5px solid transparent; }
.bk input:checked + span { background: var(--soft-red, #fdece6); color: var(--brand); border-color: var(--brand); }
.bk input:focus-visible + span { outline: 2px solid var(--brand); outline-offset: 2px; }
.plain { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; padding: 2px 0; color: var(--muted); font-size: 13px; cursor: pointer; }
.plain:hover { color: var(--ink); }
.clines { overflow-y: auto; padding: 0 16px; min-height: 120px; flex: 1; }
.none { text-align: center; padding: 28px 0; margin: 0; }
.cline { display: flex; gap: 12px; padding: 14px 0; border-bottom: 1px solid #f1ebe2; }
.cline:last-child { border-bottom: 0; }
.cgift { margin-top: 4px; font-size: 12.5px; color: var(--red-deep, #8f251b); }
.cline img, .cline .ph { width: 64px; height: 64px; border-radius: 8px; object-fit: cover; flex: none; }
.cline > .grow { min-width: 0; }
.ph { display: grid; place-items: center; background: var(--brand-soft); color: var(--brand-dark); font-size: 22px; font-weight: 700; }
.nm { font-size: 15px; line-height: 1.3; color: var(--ink); }
.pr { color: var(--price, #e5462b); font-weight: 700; font-size: 16px; margin-top: 6px; font-variant-numeric: tabular-nums; }
.acts { display: flex; flex-direction: column; align-items: flex-end; justify-content: space-between; gap: 8px; flex: none; }
.targets { display: flex; gap: 10px; }
.cnote { display: grid; gap: 8px; margin-top: 8px; padding: 10px; border-radius: 10px; background: #faf7f2; }
.cnote input { background: #fff; }
.cnote .btn { justify-self: end; }
.targets .plain { color: var(--brand); font-weight: 600; }
/* − n + in one box, the + on a light red */
.acts .stepper { border: 1px solid #ece4d8; border-radius: 9px; overflow: hidden; background: #fff; }
.acts .stepper button { width: 32px; height: 30px; border: 0; border-radius: 0; background: none; color: var(--muted); font-size: 18px; }
.acts .stepper button.fill { background: var(--soft-red, #fdece6); color: var(--brand); }
.acts .stepper > span { min-width: 30px; font-size: 14px; }
.fees { border-top: 1px solid #f1ebe2; background: #faf7f2; padding: 12px 16px; display: grid; gap: 10px; }
.fees > div { display: flex; justify-content: space-between; align-items: baseline; font-size: 13px; color: var(--muted); }
.fees b { font-weight: 500; font-variant-numeric: tabular-nums; }
.fees .sub { color: var(--ink); font-size: 14px; }
.fees .sub b { font-size: 18px; font-weight: 700; }
</style>
