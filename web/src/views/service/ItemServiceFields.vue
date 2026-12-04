<script setup lang="ts">
// A service's own parts in the item editor (docs/BOOKING_DESIGN.md §5.1): its
// length in three parts, the tidying after, online or desk only, a fixed or
// "from" price, how many people it takes, the fee for asking for someone,
// the price of each level, who does it and the kinds of room it takes. A
// class (§5.11) is booked as a seat of a session on the timetable: one
// length, one price, the teacher and the room picked when it is put on.
// The levels, people and rooms come from the schedule; when they cannot be
// read (the platform back office) what the item has is kept as it is.
import { computed, onMounted, ref } from 'vue'
import { get } from '../../api'
import { money, pick, t, toMajor, toMinor } from '../../i18n'
import type { ServiceSpec } from '../../types'
import type { ResourceKind, ServiceStaff, StaffLevel } from '../../service'
import { sellsHome } from '../../session'
import './svcStrings'
import './homeStrings'
import './classStrings'

const props = defineProps<{ base: string; cur: string; price: number }>()
const s = defineModel<ServiceSpec>({ required: true })

const levels = ref<StaffLevel[] | null>(null), staff = ref<ServiceStaff[] | null>(null), kinds = ref<ResourceKind[] | null>(null)
onMounted(async () => {
  const [l, p, k] = await Promise.all([
    get<{ levels: StaffLevel[] }>(`${props.base}/staff-levels`).then(r => r.levels).catch(() => null),
    get<{ staff: ServiceStaff[] }>(`${props.base}/service-staff?all=1`).then(r => r.staff).catch(() => null),
    get<{ kinds: ResourceKind[] }>(`${props.base}/rooms`).then(r => r.kinds).catch(() => null),
  ])
  levels.value = l; staff.value = p; kinds.value = k
})
const total = computed(() => s.value.dur_do + s.value.dur_wait + s.value.dur_do2)
// a level's price in major units; '' is the base price
const levelPrice = (id: number) => { const v = s.value.level_prices.find(x => x.level_id === id); return v ? toMajor(v.price) : '' }
function setLevelPrice(id: number, v: string) {
  const rest = s.value.level_prices.filter(x => x.level_id !== id)
  s.value.level_prices = v === '' || !Number.isFinite(Number(v)) ? rest : [...rest, { level_id: id, price: toMinor(Number(v)) }]
}
function toggle(list: 'staff_ids' | 'room_kinds', id: number) {
  const l = s.value[list]
  s.value[list] = l.includes(id) ? l.filter(x => x !== id) : [...l, id]
}
// where it is done (§5.9), asked only of a store that comes to homes
const whereOn = computed(() => sellsHome() || (!!s.value.where && s.value.where !== 'visit'))
const where = computed({ get: () => s.value.where || 'visit', set: (v: 'visit' | 'home' | 'both') => { s.value.where = v } })
// how it is booked: by time, or as a seat of a class's session; a table by the time keeps its own
const shape = computed({ get: () => s.value.book_shape || 'slot', set: (v: 'slot' | 'timed' | 'class') => {
  s.value.book_shape = v
  if (v === 'class') {
    s.value.dur_wait = 0; s.value.dur_do2 = 0; s.value.price_from = false; s.value.level_prices = []
    if (s.value.staff_need > 1) s.value.staff_need = 1
  }
} })
const isClass = computed(() => shape.value === 'class')
const chosenFee = computed({
  get: () => s.value.chosen_fee == null ? '' : String(toMajor(s.value.chosen_fee)),
  set: (v: string) => { s.value.chosen_fee = v === '' || !Number.isFinite(Number(v)) ? null : toMinor(Number(v)) },
})
</script>

<template>
  <section class="svc" data-testid="item-service">
    <h3>{{ t('bk.it.title') }}</h3>
    <label v-if="shape !== 'timed'" class="field"><span>{{ t('cl.it.shape') }}</span><select v-model="shape" data-testid="item-shape">
      <option value="slot">{{ t('cl.it.slot') }}</option><option value="class">{{ t('cl.it.class') }}</option></select></label>
    <div v-if="isClass" class="muted small">{{ t('cl.it.class_hint') }}</div>
    <div class="durs">
      <label class="field"><span>{{ t('bk.it.do') }}</span><input v-model.number="s.dur_do" type="number" min="1" max="720" required data-testid="item-dur-do" /></label>
      <label v-if="!isClass" class="field"><span>{{ t('bk.it.wait') }}</span><input v-model.number="s.dur_wait" type="number" min="0" max="720" data-testid="item-dur-wait" /></label>
      <label v-if="!isClass" class="field"><span>{{ t('bk.it.do2') }}</span><input v-model.number="s.dur_do2" type="number" min="0" max="720" data-testid="item-dur-do2" /></label>
      <label class="field"><span>{{ t('bk.it.buffer') }}</span><input v-model.number="s.buffer_min" type="number" min="0" max="120" /></label>
    </div>
    <div class="muted small">{{ t('bk.it.length', { n: total }) }} {{ t('bk.it.wait_hint') }}</div>
    <div class="row wrap">
      <label class="check"><input v-model="s.online_bookable" type="checkbox" data-testid="item-online" />{{ t('bk.it.online') }}</label>
      <label v-if="!isClass" class="check"><input v-model="s.price_from" type="checkbox" data-testid="item-price-from" />{{ t('bk.it.price_from', { p: money(toMinor(price || 0), cur) }) }}</label>
    </div>
    <div class="grid2">
      <label class="field"><span>{{ t('bk.it.need') }}</span><select v-model.number="s.staff_need">
        <option :value="1">{{ t('bk.it.need1') }}</option><option v-if="!isClass" :value="2">{{ t('bk.it.need2') }}</option><option :value="0">{{ t('bk.it.need0') }}</option></select></label>
      <label v-if="!isClass" class="field"><span>{{ t('bk.it.chosen_fee') }} ({{ cur }})</span><input v-model="chosenFee" inputmode="decimal" :placeholder="t('bk.it.chosen_fee_ph')" data-testid="item-chosen-fee" /></label>
      <label v-if="whereOn" class="field"><span>{{ t('hv.it.where') }}</span><select v-model="where" data-testid="item-where">
        <option value="visit">{{ t('hv.it.visit') }}</option><option value="home">{{ t('hv.it.home') }}</option><option value="both">{{ t('hv.it.both') }}</option></select></label>
    </div>
    <div v-if="whereOn && where !== 'visit'" class="muted small">{{ t('hv.it.hint') }}</div>
    <div v-if="levels?.length && !isClass" class="field" data-testid="item-level-prices"><span>{{ t('bk.it.levels') }} ({{ cur }})</span>
      <div class="lvp">
        <label v-for="l in levels" :key="l.id"><b>{{ pick(l.name, l.name_en) }}</b>
          <input :value="levelPrice(l.id)" type="number" min="0" step="0.01" :placeholder="String(price || 0)" @input="setLevelPrice(l.id, ($event.target as HTMLInputElement).value)" /></label>
      </div>
      <div class="muted small">{{ t('bk.it.levels_hint') }}</div>
    </div>
    <div v-if="staff?.length && s.staff_need > 0" class="field" data-testid="item-who"><span>{{ t('bk.it.who') }}</span>
      <div class="row wrap">
        <label v-for="p in staff.filter(x => x.active || s.staff_ids.includes(x.id))" :key="p.id" class="check">
          <input type="checkbox" :checked="s.staff_ids.includes(p.id)" @change="toggle('staff_ids', p.id)" />{{ p.name }}</label>
      </div>
      <div class="muted small">{{ t('bk.it.who_hint') }}</div>
    </div>
    <div v-if="kinds?.length" class="field" data-testid="item-rooms"><span>{{ t('bk.it.rooms') }}</span>
      <div class="row wrap">
        <label v-for="k in kinds" :key="k.id" class="check">
          <input type="checkbox" :checked="s.room_kinds.includes(k.id)" @change="toggle('room_kinds', k.id)" />{{ pick(k.name, k.name_en) }}</label>
      </div>
      <div class="muted small">{{ t('bk.it.rooms_hint') }}</div>
    </div>
    <div v-if="levels === null && staff === null" class="muted small">{{ t('bk.it.kept') }}</div>
  </section>
</template>

<style scoped>
.svc { margin-top: 14px; border: 1px solid var(--line); border-radius: 12px; padding: 12px; display: grid; gap: 8px; }
.svc h3 { margin: 0; }
.durs { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 0 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.row.wrap { flex-wrap: wrap; gap: 4px 18px; }
.lvp { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 6px 12px; }
.lvp label { display: flex; align-items: center; gap: 6px; }
.lvp b { font-weight: 600; white-space: nowrap; }
.lvp input { flex: 1; min-width: 0; }
@media (max-width: 560px) { .durs { grid-template-columns: 1fr 1fr; } }
</style>
