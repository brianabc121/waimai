<script setup lang="ts">
// Adding a service on the booking page (docs/SERVICE_STORE_STYLE_DESIGN.md
// FD15): the same cards as on the store's page, for the guest it was opened
// for. 选 adds it at once; the picture and the name open its page.
import { ref } from 'vue'
import type { StoreBooking } from '../../service'
import { t } from '../../i18n'
import LookSheet from './LookSheet.vue'
import SvcCardBox from './SvcCard.vue'
import SvcSheet from './SvcSheet.vue'
import type { PickedLine, SvcCard } from './svcLook'

const props = defineProps<{ cats: { id: number; name: string; cards: SvcCard[] }[]; picked: PickedLine[]; currency: string; book: StoreBooking | null; word: string }>()
const emit = defineEmits<{ close: []; toggle: [l: PickedLine]; swap: [from: number, to: PickedLine] }>()
const open = ref<{ card: SvcCard; start: PickedLine } | null>(null)
const cardOf = (id: number) => props.cats.flatMap(c => c.cards).find(c => c.items.some(i => i.id === id))
const mine = () => props.picked.find(l => open.value?.card.items.some(i => i.id === l.item_id))
function show(l: PickedLine) { const card = cardOf(l.item_id); if (card) open.value = { card, start: l } }
function pick(l: PickedLine) { const m = mine(); if (m) emit('swap', m.item_id, l); else emit('toggle', l); open.value = null }
function drop() { const m = mine(); if (m) emit('toggle', m); open.value = null }
</script>

<template>
  <LookSheet :name="t('bk.services')" data-testid="book-add-sheet" @close="emit('close')">
    <div class="in"><h2>{{ t('bk.services') }}</h2>
      <template v-for="c in cats" :key="c.id"><h3 v-if="cats.length > 1">{{ c.name }}</h3>
        <div class="cards"><SvcCardBox v-for="x in c.cards" :key="x.key" :card="x" :picked="picked" :currency="currency" @open="show" @toggle="emit('toggle', $event)" @swap="(f, l) => emit('swap', f, l)" /></div></template>
    </div>
    <template #foot><button type="button" class="btn primary block big" data-testid="book-add-done" @click="emit('close')">{{ t('bk.s.keep') }}</button></template>
  </LookSheet>
  <SvcSheet v-if="open" :key="open.card.key" :card="open.card" :start="open.start" :line="mine()" :currency="currency" :book="book" :word="word" can-book plain @close="open = null" @pick="pick" @drop="drop" />
</template>

<style scoped>
.in { padding: 16px 14px; } h2 { margin: 2px 0 12px; font-size: 18px; } h3 { margin: 14px 0 8px; font-size: 14px; }
.cards { display: grid; gap: 9px; }
</style>
