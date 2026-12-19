<script setup lang="ts">
// Choosing what goes with one item before it goes in the cart
// (docs/OPTION_TEMPLATE_DESIGN.md §4.4): one block per option group or option
// template, each under its own title with how many may be picked, in the
// item's order; a priced choice shows its price, and a template that allows
// it lets one choice be taken more than once (珍珠 ×2); the item note always
// last: the store's tags and a box to type in. Choices the store picked to
// start with (中杯) come picked; a choice that adds time says so. The price
// at the bottom follows the choices. Used by the store page and the table menu.
// A signed-in customer (memory) gets 我常写的 above the box: the phrases they
// wrote before, this item's first (docs/NOTE_MEMORY_DESIGN.md §6.3).
import { computed, onMounted, reactive, ref } from 'vue'
import { money, mn, mt, t } from '../i18n'
import { blocks, minsOf, notePlaceholder, presets, rule, tagRule, tagsMissing, type Block } from '../notes'
import type { Item, OptionGroup } from '../types'
import NotePicker from './NotePicker.vue'
import NoteMemoryChips from './NoteMemoryChips.vue'
import CustomerMemoryManage from './CustomerMemoryManage.vue'
import { customerMemory, loadCustomerMemory } from '../customerMemory'
import { memShown } from '../noteMemory'

const props = defineProps<{ item: Item; currency: string; memory?: boolean }>()
const emit = defineEmits<{ add: [optionIds: number[], qty: number, note: string, tags: number[]]; close: [] }>()

// chosen counts each option: 1 normally, more for several portions
const st = reactive<{ chosen: Record<number, number>; qty: number; note: string; tags: number[] }>({ chosen: presets(props.item), qty: 1, note: '', tags: [] })
const list = computed<Block[]>(() => blocks(props.item))
const MAX_PORTIONS = 20

const kinds = (g: OptionGroup) => g.options.filter(o => (st.chosen[o.id] ?? 0) > 0).length
function toggle(g: OptionGroup, id: number) {
  if (st.chosen[id]) { delete st.chosen[id]; return }
  if (g.max_select === 1) for (const o of g.options) delete st.chosen[o.id]
  else if (kinds(g) >= g.max_select) return
  st.chosen[id] = 1
}
function more(g: OptionGroup, id: number, d: number) {
  const n = (st.chosen[id] ?? 0) + d
  if (n <= 0) { delete st.chosen[id]; return }
  if (!st.chosen[id] && kinds(g) >= g.max_select) return
  st.chosen[id] = Math.min(MAX_PORTIONS, n)
}

const optionIds = computed(() => Object.entries(st.chosen).flatMap(([id, n]) => Array<number>(n).fill(Number(id))))
const missing = computed(() => {
  const g = props.item.groups.find(g => kinds(g) < g.min_select)
  if (g) return mn(g)
  const n = tagsMissing(props.item, st.tags)
  return n ? mn(n) : ''
})
const price = computed(() => {
  const all = new Map(props.item.groups.flatMap(g => g.options).map(o => [o.id, o.price_delta]))
  return (props.item.price + optionIds.value.reduce((s, id) => s + (all.get(id) ?? 0), 0)) * st.qty
})
// the time the choices add, for one (services)
const mins = computed(() => {
  const all = new Map(props.item.groups.flatMap(g => g.options).map(o => [o.id, o.extra_min ?? 0]))
  return optionIds.value.reduce((s, id) => s + (all.get(id) ?? 0), 0)
})

// 我常写的: none of the store's own tags of this note
const memOpen = ref(false)
onMounted(() => { if (props.memory) void loadCustomerMemory() })
function mine(b: Block): string[] {
  if (!props.memory || b.kind === 'group') return []
  return memShown(customerMemory.value, 'item', { itemId: props.item.id, skip: b.notes.tags.flatMap(x => [x.name, x.name_en, mn(x)]) })
}

function add() {
  if (missing.value) return
  emit('add', optionIds.value, st.qty, st.note.trim(), st.tags)
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet" data-testid="choice-sheet">
      <div class="sheet-head">
        <h2>{{ mn(item) }}</h2>
        <div class="muted small" v-if="item.description">{{ mt(item.description, item.description_tr) }}</div>
      </div>
      <div class="sheet-body stack">
        <template v-for="b in list" :key="b.kind + (b.kind === 'group' ? b.group.id : b.notes.id)">
          <div v-if="b.kind === 'group'" class="cs-block" data-testid="sheet-group">
            <div class="row between"><h3>{{ mn(b.group) }}</h3><span class="muted small">{{ rule(b.group.min_select, b.group.max_select) }}</span></div>
            <template v-for="o in b.group.options" :key="o.id">
              <div v-if="b.group.qty" class="opt" :class="{ off: o.sold_out }" data-testid="sheet-opt">
                <span class="grow">{{ mn(o) }}<span v-if="o.sold_out" class="muted small"> · {{ t('sold_out') }}</span></span>
                <span v-if="o.extra_min" class="muted small mins">{{ minsOf(o.extra_min) }}</span>
                <span class="price muted" v-if="o.price_delta">+{{ money(o.price_delta, currency) }}</span>
                <span class="stepper sm">
                  <button v-if="st.chosen[o.id]" type="button" :aria-label="t('ax.less', { name: mn(o) })" @click="more(b.group, o.id, -1)">−</button>
                  <span v-if="st.chosen[o.id]" data-testid="opt-qty">{{ st.chosen[o.id] }}</span>
                  <button type="button" class="fill" :disabled="o.sold_out" :aria-label="t('ax.add', { name: mn(o) })" data-testid="opt-more" @click="more(b.group, o.id, 1)">+</button></span>
              </div>
              <label v-else class="opt" :class="{ off: o.sold_out }" data-testid="sheet-opt">
                <input :type="b.group.max_select === 1 ? 'radio' : 'checkbox'" :checked="!!st.chosen[o.id]" :disabled="o.sold_out" @click.prevent="toggle(b.group, o.id)" />
                <span class="grow">{{ mn(o) }}<span v-if="o.sold_out" class="muted small"> · {{ t('sold_out') }}</span></span>
                <span v-if="o.extra_min" class="muted small mins">{{ minsOf(o.extra_min) }}</span>
                <span class="price muted" v-if="o.price_delta">+{{ money(o.price_delta, currency) }}</span>
              </label>
            </template>
          </div>
          <div v-else-if="b.kind === 'tags'" class="cs-block" data-testid="sheet-notes">
            <div class="row between"><h3>{{ mn(b.notes) }}</h3><span class="muted small">{{ tagRule(b.notes) }}</span></div>
            <NotePicker v-model="st.tags" :groups="[b.notes]" bare />
          </div>
          <div v-else class="cs-block cs-note" data-testid="sheet-item-note">
            <div class="row between"><h3>{{ mn(b.notes) }}</h3><span class="muted small">{{ t('nt.chars', { n: [...st.note].length, max: b.notes.max_chars ?? 50 }) }}</span></div>
            <NotePicker v-if="b.notes.tags.length" v-model="st.tags" :groups="[b.notes]" bare />
            <NoteMemoryChips v-if="memory" v-model="st.note" class="cs-mem" pill manage :label="t('nm.c.mine')" :mine="mine(b)"
              :max="b.notes.max_chars ?? 50" @manage="memOpen = true" />
            <textarea v-model="st.note" rows="2" :maxlength="b.notes.max_chars ?? 50" :placeholder="notePlaceholder(b.notes)" data-testid="sheet-note"></textarea>
          </div>
        </template>
      </div>
      <div class="sheet-foot row between">
        <span class="stepper"><button @click="st.qty = Math.max(1, st.qty - 1)" :aria-label="t('ax.less', { name: mn(item) })">−</button><span>{{ st.qty }}</span><button class="fill" @click="st.qty = Math.min(99, st.qty + 1)" :aria-label="t('ax.add', { name: mn(item) })">+</button></span>
        <span v-if="mins" class="muted small mins" data-testid="sheet-mins">{{ minsOf(mins) }}</span>
        <button class="btn primary grow" :disabled="!!missing" data-testid="sheet-add" @click="add">
          {{ missing ? `${t('required')}: ${missing}` : `${t('add_to_cart')} · ${money(price, currency)}` }}
        </button>
      </div>
    </div>
    <CustomerMemoryManage v-if="memOpen" :fields="['item', 'order']" :item-id="item.id" :item-name="mn(item)" @close="memOpen = false" />
  </div>
</template>

<style scoped>
.cs-block h3 { margin: 0 0 6px; overflow-wrap: anywhere; min-width: 0; }
.cs-block .row > .small { flex: none; }
.cs-block + .cs-block { border-top: 1px solid var(--line); padding-top: 10px; }
.cs-mem { margin-top: 8px; }
.cs-note textarea { width: 100%; margin-top: 8px; resize: vertical; font: inherit; }
.opt { display: flex; align-items: center; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line); cursor: pointer; }
.opt.off { opacity: .5; }
.stepper.sm button { width: 28px; height: 28px; }
.mins { white-space: nowrap; }
</style>
