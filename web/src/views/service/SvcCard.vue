<script setup lang="ts">
// One service on a service store's page (docs/SERVICE_STORE_STYLE_DESIGN.md
// §3.3): its picture, two lines about it, its lengths (a service sold in
// several is one card, FD4; so are the lengths it has as a choice), its price
// and 选 / ✓ 已选. The picture and the name open its page (SvcSheet). Which
// item is booked never changes: a length is the store's own item or choice.
import { computed, ref, watch } from 'vue'
import type { Item } from '../../types'
import { t } from '../../i18n'
import { presetOptions } from '../../service'
import { lensOf, withLen, type Len, type PickedLine, type SvcCard } from './svcLook'
import { lenMins, lenText, lineOf, minsOf, priceText } from './svcWords'

const props = defineProps<{ card: SvcCard; picked: PickedLine[]; currency: string; top?: boolean; deal?: (id: number) => string }>()
const emit = defineEmits<{ open: [l: PickedLine]; toggle: [l: PickedLine]; swap: [from: number, to: PickedLine] }>()

const mine = computed(() => props.picked.find(l => props.card.items.some(i => i.id === l.item_id)))
// the length on show: the one picked, else the last tapped, else the shortest
const last = ref<PickedLine>(lineOf(props.card.items[0]))
watch(mine, l => { if (l) last.value = l }, { immediate: true })
const line = computed(() => mine.value ?? last.value)
const it = computed<Item>(() => props.card.items.find(i => i.id === line.value.item_id) ?? props.card.items[0])
const lens = computed(() => lensOf(props.card.items))
const on = (l: Len) => l.item.id === it.value.id && (!l.opt || line.value.option_ids.includes(l.opt))
const idsOf = (l: Len) => withLen(l, l.item.id === it.value.id ? line.value.option_ids : presetOptions(l.item))
function choose(l: Len) {
  const to = lineOf(l.item, idsOf(l)), from = mine.value?.item_id
  last.value = to
  if (from) emit('swap', from, to)
}
const about = computed(() => it.value.description_tr || it.value.description)
const tag = computed(() => props.deal?.(it.value.id) ?? '')
</script>

<template>
  <article class="sv-card" :class="{ on: !!mine }" :data-testid="'svc-card-' + card.name">
    <button v-if="it.image_url" type="button" class="im" tabindex="-1" aria-hidden="true" @click="emit('open', line)"><img v-small="104" :src="it.image_url" alt="" loading="lazy" /></button>
    <div class="bd">
      <button type="button" class="nm" :aria-label="t('bk.s.more_about', { name: card.name })" :data-testid="'svc-open-' + it.name" @click="emit('open', line)">
        <b>{{ card.name }}</b><span v-if="top" class="top">{{ t('bk.s.popular') }}</span></button>
      <p v-if="about">{{ about }}</p>
      <div v-if="lens.length > 1" class="lens">
        <button v-for="l in lens" :key="l.item.id + '.' + l.opt" type="button" class="len" :class="{ on: on(l) }" :aria-pressed="on(l)" data-testid="svc-len" :data-min="lenMins(l)" @click="choose(l)">{{ lenText(lenMins(l)) }}</button>
      </div>
      <div v-else class="lens"><span class="len one">{{ lenText(minsOf(it, line.option_ids)) }}</span></div>
      <div class="ft">
        <span class="pr">{{ priceText(it, currency, line.option_ids) }}</span>
        <span v-if="tag" class="deal">{{ tag }}</span>
        <span v-if="card.sold" class="sold">{{ t('bk.s.times', { n: card.sold }) }}</span>
        <button type="button" class="pick" data-help="svc-pick" :class="{ on: !!mine }" :aria-pressed="!!mine" :data-testid="'svc-item-' + it.name" :aria-label="`${t(mine ? 'bk.s.picked' : 'bk.s.pick')} ${card.name}`" @click="emit('toggle', line)">
          <template v-if="mine">✓ </template>{{ t(mine ? 'bk.s.picked' : 'bk.s.pick') }}</button>
      </div>
    </div>
  </article>
</template>

<style scoped>
.sv-card { display: flex; gap: 11px; min-width: 0; padding: 10px; background: #fffdf9; border: 1px solid #efe3d1; border-radius: 14px; }
.sv-card.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); background: #fff8f4; }
.sv-card button { font: inherit; cursor: pointer; }
.im { flex: none; border: 0; padding: 0; background: none; width: 92px; height: 92px; }
.im img { width: 100%; height: 100%; object-fit: cover; border-radius: 11px; display: block; }
.bd { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 5px; }
.nm { border: 0; background: none; padding: 0; text-align: start; color: var(--ink); display: flex; flex-wrap: wrap; align-items: center; gap: 3px 6px; }
.nm b { font-size: 15.5px; line-height: 1.35; overflow-wrap: anywhere; }
.top { font-size: 11px; line-height: 17px; padding: 0 6px; border-radius: 5px; background: #fdeec6; color: #8a5a10; white-space: nowrap; }
.bd p { margin: 0; font-size: 12.5px; line-height: 1.5; color: var(--muted); display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
.lens { display: flex; flex-wrap: wrap; gap: 6px; }
.len { border: 1px solid #e3d3bb; background: #fff; color: var(--ink); border-radius: 7px; padding: 2px 9px; font-size: 12.5px !important; line-height: 18px; }
.len.on { border-color: var(--brand); color: var(--brand); background: #fff4f2; font-weight: 600; }
.len.one { border-color: transparent; background: #f3e6d2; color: #6f5a49; }
.ft { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; margin-top: auto; }
.pr { font-size: 17px; font-weight: 700; color: var(--red, var(--brand)); white-space: nowrap; }
.sold { font-size: 12px; color: var(--muted); }
.deal { font-size: 11px; line-height: 17px; padding: 0 6px; border-radius: 5px; background: #fbe3dc; color: var(--red, var(--brand)); white-space: nowrap; }
.pick { margin-inline-start: auto; min-width: 46px; border: 1.3px solid var(--brand); background: #fff; color: var(--brand); border-radius: 999px; padding: 3px 13px; font-size: 13.5px !important; line-height: 20px; font-weight: 600; white-space: nowrap; }
.pick.on { background: var(--brand); color: #fff; }
@media (min-width: 1024px) { .im { width: 104px; height: 104px; } }
</style>
