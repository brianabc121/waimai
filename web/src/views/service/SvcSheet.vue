<script setup lang="ts">
// A service's page (docs/SERVICE_STORE_STYLE_DESIGN.md FD6): its pictures,
// what it is, its lengths and add-ons with their prices, who does it. What is
// chosen here goes with it to the booking page.
import { computed, ref } from 'vue'
import { money, pick, t } from '../../i18n'
import { canServe, presetOptions, toggleOption, type PublicStaff, type StoreBooking } from '../../service'
import type { Item } from '../../types'
import LookSheet from './LookSheet.vue'
import { lengthGroup, lensOf, withLen, type Len, type PickedLine, type SvcCard } from './svcLook'
import { lenIds, lenMins, lenText, lineOf, minsOf, priceText } from './svcWords'

const props = defineProps<{ card: SvcCard; start: PickedLine; line?: PickedLine; currency: string; book: StoreBooking | null; word: string; canBook: boolean
  // plain: on the booking page, which has the people on it
  plain?: boolean }>()
const emit = defineEmits<{ close: []; pick: [l: PickedLine]; drop: []; person: [p: PublicStaff] }>()

const at = ref((props.line ?? props.start).item_id)
const it = computed(() => props.card.items.find(i => i.id === at.value) ?? props.card.items[0])
const ids = ref<number[]>((props.line ?? props.start).option_ids)
const lens = computed(() => lensOf(props.card.items))
const on = (l: Len) => l.item.id === it.value.id && (!l.opt || ids.value.includes(l.opt))
const idsOf = (l: Len) => withLen(l, l.item.id === it.value.id ? ids.value : presetOptions(l.item))
function length(l: Len) {
  ids.value = l.item.id !== at.value && props.line?.item_id === l.item.id ? props.line.option_ids : idsOf(l)
  at.value = l.item.id
}

const pics = computed(() => [it.value.image_url, ...(it.value.photos ?? [])].filter(Boolean))
const pic = ref(0)
const onScroll = (e: Event) => { const el = e.target as HTMLElement; pic.value = Math.round(Math.abs(el.scrollLeft) / el.clientWidth) }
const byLength = computed(() => lengthGroup(it.value)?.id)
const groups = computed(() => it.value.groups.filter(g => !(lens.value[0]?.opt && g.id === byLength.value) && g.options.some(o => !o.sold_out)))
const about = computed(() => it.value.description_tr || it.value.description)
const more = computed(() => it.value.details_tr || it.value.details || '')
const people = computed(() => !props.plain && (it.value.service?.staff_need ?? 1) > 0 ? (props.book?.staff ?? []).filter(p => canServe(it.value, p.id)) : [])
const rooms = computed(() => (props.book?.room_kinds ?? []).filter(k => it.value.service?.room_kinds.includes(k.id)).map(k => pick(k.name, k.name_en)))
const facts = computed(() => [props.card.sold ? t('bk.s.times', { n: props.card.sold }) : '', rooms.value.join(' / '),
  (it.value.service?.staff_need ?? 1) > 1 ? t('bk.s.two', { n: it.value.service!.staff_need, word: props.word }) : ''].filter(Boolean).join(' · '))
const first = (e: Event) => { (e.target as HTMLElement).style.display = 'none' }
</script>

<template>
  <LookSheet :name="card.name" :over="!!pics.length" data-testid="svc-sheet" @close="emit('close')">
    <div v-if="pics.length" class="pics">
      <div class="track" @scroll.passive="onScroll"><img v-for="(x, i) in pics" :key="x" :src="x" alt="" :loading="i ? 'lazy' : 'eager'" @error="first" /></div>
      <span v-if="pics.length > 1" class="n">{{ pic + 1 }} / {{ pics.length }}</span>
    </div>
    <div class="in" :class="{ bare: !pics.length }">
      <h2>{{ card.name }}</h2>
      <p v-if="facts" class="facts">{{ facts }}</p>
      <p v-if="about" class="about">{{ about }}</p>
      <h3>{{ t('bk.s.length') }}</h3>
      <div class="lens">
        <button v-for="l in lens" :key="l.item.id + '.' + l.opt" type="button" class="len" :class="{ on: on(l) }" :aria-pressed="on(l)" data-testid="sheet-len" :data-min="lenMins(l)" @click="length(l)">
          <b>{{ lenText(lenMins(l)) }}</b><span>{{ priceText(l.item, currency, lenIds(l)) }}</span></button>
      </div>
      <template v-for="g in groups" :key="g.id">
        <h3>{{ g.name_tr || pick(g.name, g.name_en) }}<small v-if="!g.min_select">{{ t('bk.s.optional') }}</small></h3>
        <div class="opts">
          <button v-for="o in g.options.filter(x => !x.sold_out)" :key="o.id" type="button" class="opt" :class="{ on: ids.includes(o.id) }" :aria-pressed="ids.includes(o.id)" @click="ids = toggleOption(it, ids, g.id, o.id)">
            {{ o.name_tr || pick(o.name, o.name_en) }}<template v-if="o.price_delta"> +{{ money(o.price_delta, currency) }}</template><template v-if="o.extra_min"> · +{{ t('bk.minutes', { n: o.extra_min }) }}</template></button>
        </div>
      </template>
      <template v-if="more"><h3>{{ t('bk.s.details') }}</h3><p class="more">{{ more }}</p></template>
      <template v-if="people.length"><h3>{{ t('bk.s.who') }}</h3>
        <div class="who"><button v-for="p in people" :key="p.id" type="button" @click="emit('person', p)">
          <img v-if="p.photo" v-small="30" :src="p.photo" alt="" /><span v-else class="ph" aria-hidden="true">{{ p.name.slice(0, 1) }}</span>{{ p.name }}</button></div></template>
    </div>
    <template #foot>
      <span class="sum"><b>{{ priceText(it, currency, ids) }}</b><small>{{ lenText(minsOf(it, ids)) }}</small></span>
      <button v-if="line" type="button" class="btn" data-testid="sheet-drop" @click="emit('drop')">{{ t('bk.s.drop') }}</button>
      <button v-else type="button" class="btn" @click="emit('close')">{{ t('bk.s.look_on') }}</button>
      <button type="button" class="btn primary" :disabled="!canBook" data-testid="sheet-pick" @click="emit('pick', lineOf(it, ids))">{{ t(line ? 'bk.s.keep' : 'bk.s.pick_this') }}</button>
    </template>
  </LookSheet>
</template>

<style scoped>
.pics { position: relative; }
.track { display: flex; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; background: #f4e7d3; }
.track::-webkit-scrollbar { display: none; }
.track img { flex: 0 0 100%; width: 100%; aspect-ratio: 16 / 9; object-fit: cover; scroll-snap-align: start; display: block; }
.n { position: absolute; bottom: 10px; inset-inline-end: 12px; padding: 2px 10px; border-radius: 999px; background: rgba(0, 0, 0, .5); color: #fff; font-size: 12px; }
.in { padding: 14px 16px 16px; }
.in.bare { padding-top: 18px; } .in.bare h2 { padding-inline-end: 40px; }
h2 { margin: 0; font-size: 19px; overflow-wrap: anywhere; }
h3 { margin: 14px 0 7px; font-size: 14px; } h3 small { margin-inline-start: 6px; font-weight: 400; font-size: 12.5px; color: var(--muted); }
p { margin: 6px 0 0; font-size: 13.5px; line-height: 1.65; overflow-wrap: anywhere; }
.facts { color: var(--muted); font-size: 12.5px; margin-top: 4px; }
.more { white-space: pre-wrap; margin-top: 0; }
.lens { display: grid; grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 8px; }
.len { display: flex; justify-content: space-between; align-items: center; gap: 8px; border: 1px solid #e3d3bb; background: #fff; border-radius: 10px; padding: 9px 12px; font: inherit; font-size: 14px; color: var(--ink); cursor: pointer; }
.len span { color: var(--red, var(--brand)); font-weight: 700; }
.len.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); background: #fff8f4; }
.opts { display: flex; flex-wrap: wrap; gap: 7px; }
.opt { border: 1px solid #e3d3bb; background: #fff; border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; color: var(--ink); cursor: pointer; }
.opt.on { border-color: var(--brand); color: var(--brand); background: #fff4f2; font-weight: 600; }
.who { display: flex; flex-wrap: wrap; gap: 6px 14px; }
.who button { display: inline-flex; align-items: center; gap: 6px; border: 0; background: none; padding: 2px 0; font: inherit; font-size: 13.5px; color: var(--ink); cursor: pointer; }
.who img, .who .ph { width: 30px; height: 30px; border-radius: 50%; object-fit: cover; }
.who .ph { background: #f4e7d3; display: grid; place-items: center; font-weight: 700; font-size: 13px; color: var(--brand); }
.sum { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 6px; }
.sum b { font-size: 19px; color: var(--red, var(--brand)); } .sum small { color: var(--muted); font-size: 12.5px; }
</style>
