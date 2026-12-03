<script setup lang="ts">
// The desk books for a guest (代约), opens an order for someone walking in
// (直接来开单), moves a booking (改约) or adds to an order the guest is here
// for (加项目、卖商品) (docs/BOOKING_DESIGN.md §8.3, docs/ORDER_KIND_DESIGN.md §6).
// The free times and every amount come from the server.
import { computed, reactive, ref, watch } from 'vue'
import { ApiError, newKey, post } from '../../api'
import { money, pick, t } from '../../i18n'
import type { Order } from '../../types'
import { addDays, atZone, canServe, dayLabel, hm, listPrice, presetOptions, serviceLines, serviceMinutes, todayIn, toggleOption,
  type BookedOrder, type BookingEstimate, type ServiceLineInput, type SlotDay } from '../../service'
import type { Desk } from './desk'
import '../manualStrings'

const props = defineProps<{ desk: Desk; mode: 'new' | 'walkin' | 'move' | 'add'; tz: string; currency: string
  order?: Order | null; at?: { day: string; time: string; staffId: number } | null }>()
const emit = defineEmits<{ close: []; done: [orderId: number] }>()
const m = (v: number) => money(v, props.currency)
const error = ref(''), busy = ref(false)

// ---- who it is for ----
const guest = reactive({ phone: '', name: '', source: 'phone' })
const SOURCES = ['phone', 'wechat', 'whatsapp', 'line', 'other']

// ---- what each guest wants ----
interface Line extends ServiceLineInput { key: number }
let seq = 0
const lines = ref<Line[]>([])
const goods = ref<{ item_id: number; qty: number }[]>([])
function addLine(itemId: number, g = 1) {
  const it = props.desk.itemById.value.get(itemId)
  if (!it) return
  const staffId = props.at?.staffId && canServe(it, props.at.staffId) && !lines.value.length ? props.at.staffId : 0
  lines.value.push({ key: ++seq, guest: g, item_id: itemId, option_ids: presetOptions(it), staff_id: staffId, gender: '', room_kind_id: 0 })
}
const guests = computed(() => Math.max(1, ...lines.value.map(l => l.guest)))
const itemOf = (l: Line) => props.desk.itemById.value.get(l.item_id)!
const servers = (l: Line) => props.desk.staff.value.filter(s => s.active && canServe(itemOf(l), s.id))
const roomKinds = (l: Line) => props.desk.rooms.value.filter(k => itemOf(l).service?.room_kinds.includes(k.id))
const genderPick = computed(() => !!props.desk.setup.value?.settings.gender_pick)

// ---- when ----
const day = ref(props.at?.day || props.order?.service?.starts_at && hmDay(props.order.service.starts_at) || todayIn(props.tz))
function hmDay(iso: string) { return new Date(iso).toLocaleDateString('en-CA', { timeZone: props.tz }) }
const days = computed(() => Array.from({ length: 14 }, (_, i) => addDays(todayIn(props.tz), i)))
const slots = ref<SlotDay[]>([]), time = ref(props.at?.time ?? ''), force = ref(false)
const needsTime = computed(() => props.mode === 'new' || props.mode === 'move')
// the lines asked about: a move asks with the order's own service lines
const asked = computed<ServiceLineInput[]>(() => props.mode === 'move' && props.order
  ? serviceLines(props.order).filter(i => !i.svc?.extends_id).map(i => ({ guest: i.svc?.guest ?? 1, item_id: i.item_id,
      option_ids: i.options.filter(o => !o.system && o.option_id).map(o => o.option_id!), staff_id: i.svc?.staff_chosen ? i.svc.staff_id ?? 0 : 0,
      resource_id: i.svc?.resource_id ?? 0 }))
  : lines.value.map(({ key: _k, ...l }) => ({ ...l, room_kind_id: l.room_kind_id || undefined })))
let slotTurn = 0
async function loadSlots() {
  if (!needsTime.value || !asked.value.length) { slots.value = []; return }
  const mine = ++slotTurn
  try {
    const r = await post<{ days: SlotDay[] }>(`${props.desk.base.value}/service-slots`, { from: day.value, days: 1, lines: asked.value,
      skip: props.mode === 'move' ? props.order?.id ?? 0 : 0 })
    if (mine === slotTurn) slots.value = r.days
  } catch (e) { if (mine === slotTurn) error.value = (e as Error).message }
}
watch([day, asked], () => { void loadSlots() }, { deep: true, immediate: true })
const times = computed(() => slots.value[0]?.times ?? [])

// ---- what it costs (the server's estimate) ----
const estimate = ref<BookingEstimate | null>(null)
const start = computed(() => props.mode === 'walkin' ? new Date().toISOString() : time.value ? atZone(day.value, time.value, props.tz) : '')
let estTurn = 0
async function loadEstimate() {
  estimate.value = null
  if ((props.mode !== 'new' && props.mode !== 'walkin') || !lines.value.length || !start.value) return
  const mine = ++estTurn
  try {
    const e = await post<BookingEstimate>(`${props.desk.base.value}/service-estimate`, { start: start.value, lines: asked.value, force: force.value })
    if (mine === estTurn) estimate.value = e
  } catch (e) { if (mine === estTurn) error.value = (e as Error).message }
}
watch([start, asked, force], () => { error.value = ''; void loadEstimate() }, { deep: true })

const ready = computed(() => {
  if (busy.value) return false
  switch (props.mode) {
    case 'new': return lines.value.length > 0 && !!time.value && !!estimate.value && /^\+?\d{6,}$/.test(guest.phone.replace(/[\s-]/g, ''))
    case 'walkin': return lines.value.length > 0 && !!estimate.value
    case 'move': return !!time.value
    case 'add': return lines.value.length > 0 || goods.value.some(g => g.qty > 0)
  }
  return false
})
const key = newKey()
async function go() {
  if (!ready.value) return
  busy.value = true; error.value = ''
  try {
    if (props.mode === 'new' || props.mode === 'walkin') {
      const phone = guest.phone.replace(/[\s-]/g, '')
      const r = await post<BookedOrder>(`${props.desk.base.value}/service-orders`, {
        start: start.value, lines: asked.value, walk_in: props.mode === 'walkin', force: force.value,
        customer_name: guest.name.trim(), expected_total: estimate.value?.totals.total,
        member: phone ? { phone, name: guest.name.trim(), source: guest.source } : { phone: '', name: guest.name.trim(), source: guest.source },
      }, { 'Idempotency-Key': key })
      emit('done', r.order_id)
    } else if (props.mode === 'move' && props.order) {
      await post(`/merchant/service-orders/${props.order.id}/move`, { start: start.value, force: force.value, expected_version: props.order.version })
      emit('done', props.order.id)
    } else if (props.mode === 'add' && props.order) {
      await post(`/merchant/service-orders/${props.order.id}/add`, { services: asked.value, force: force.value, expected_version: props.order.version,
        goods: goods.value.filter(g => g.qty > 0).map(g => ({ item_id: g.item_id, qty: g.qty, option_ids: presetOptions(props.desk.itemById.value.get(g.item_id)!) })) })
      emit('done', props.order.id)
    }
  } catch (e) {
    if (e instanceof ApiError && e.code === 'SLOT_TAKEN') { error.value = t('bk.taken'); void loadSlots() }
    else if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') error.value = t('bk.changed')
    else error.value = (e as Error).message
  }
  busy.value = false
}
const title = computed(() => t(`bk.sheet.${props.mode}`))
const qtyOf = (id: number) => goods.value.find(g => g.item_id === id)?.qty ?? 0
function setQty(id: number, d: number) {
  const g = goods.value.find(x => x.item_id === id)
  if (g) g.qty = Math.max(0, g.qty + d)
  else if (d > 0) goods.value.push({ item_id: id, qty: 1 })
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet bks" data-testid="bk-sheet" :data-mode="mode">
      <div class="sheet-head row between"><h2>{{ title }}</h2><button class="btn link" @click="emit('close')">✕</button></div>
      <div v-if="error" class="banner bad" data-testid="bk-error">{{ error }}</div>

      <section v-if="mode === 'new' || mode === 'walkin'" class="sec">
        <h3>{{ t('bk.guest') }}</h3>
        <div class="row2">
          <input v-model="guest.phone" inputmode="tel" :placeholder="mode === 'walkin' ? t('bk.phone_opt') : t('bk.phone')" data-testid="bk-phone" />
          <input v-model="guest.name" :placeholder="t('bk.name')" data-testid="bk-name" />
        </div>
        <div class="ox-chips"><button v-for="s in SOURCES" :key="s" :class="{ on: guest.source === s }" @click="guest.source = s">{{ t('vo.src.' + s) }}</button></div>
      </section>

      <section v-if="mode !== 'move'" class="sec">
        <h3>{{ t('bk.services') }}</h3>
        <div v-for="l in lines" :key="l.key" class="line" data-testid="bk-line">
          <div class="lh"><b>{{ pick(itemOf(l).name, itemOf(l).name_en) }}</b>
            <span class="muted small">{{ t('bk.minutes', { n: serviceMinutes(itemOf(l), l.option_ids) }) }}</span>
            <select v-if="guests > 1 || lines.length > 1" v-model.number="l.guest" class="gsel" :aria-label="t('bk.guest_no')">
              <option v-for="g in guests + 1" :key="g" :value="g">{{ t('bk.guest_n', { n: g }) }}</option></select>
            <button class="btn link" :aria-label="t('bk.remove')" @click="lines = lines.filter(x => x !== l)">✕</button></div>
          <div v-for="g in itemOf(l).groups" :key="g.id" class="ox-chips opts">
            <span class="muted small">{{ pick(g.name, g.name_en) }}</span>
            <button v-for="o in g.options" :key="o.id" :class="{ on: l.option_ids.includes(o.id) }" :disabled="o.sold_out"
              @click="l.option_ids = toggleOption(itemOf(l), l.option_ids, g.id, o.id)">{{ pick(o.name, o.name_en) }}<template v-if="o.price_delta"> +{{ m(o.price_delta) }}</template></button>
          </div>
          <div class="ox-chips who">
            <button :class="{ on: !l.staff_id }" data-testid="bk-anyone" @click="l.staff_id = 0">{{ t('bk.anyone') }} · {{ m(itemOf(l).price) }}</button>
            <button v-for="s in servers(l)" :key="s.id" :class="{ on: l.staff_id === s.id }" data-testid="bk-staff" @click="l.staff_id = s.id">
              {{ s.name }}<small v-if="s.level_name"> {{ s.level_name }}</small> · {{ m(listPrice(itemOf(l), s.level_id)) }}</button>
          </div>
          <div v-if="!l.staff_id && genderPick" class="ox-chips">
            <button v-for="g in ['', 'f', 'm']" :key="g" :class="{ on: (l.gender ?? '') === g }" @click="l.gender = g as '' | 'f' | 'm'">{{ t('bk.gender.' + (g || 'any')) }}</button>
          </div>
          <div v-if="roomKinds(l).length > 1" class="ox-chips">
            <button v-for="k in roomKinds(l)" :key="k.id" :class="{ on: (l.room_kind_id || itemOf(l).service?.room_kinds[0]) === k.id }" @click="l.room_kind_id = k.id">
              {{ pick(k.name, k.name_en) }}<template v-if="k.fee"> +{{ m(k.fee) }}</template></button>
          </div>
        </div>
        <div class="add">
          <select data-testid="bk-add-service" :value="0" @change="addLine(Number(($event.target as HTMLSelectElement).value)); ($event.target as HTMLSelectElement).value = '0'">
            <option :value="0">{{ t('bk.add_service') }}</option>
            <option v-for="it in desk.services.value" :key="it.id" :value="it.id">{{ pick(it.name, it.name_en) }} · {{ m(it.price) }}</option>
          </select>
          <button v-if="lines.length" class="btn" @click="addLine(lines[lines.length - 1].item_id, guests + 1)">{{ t('bk.add_guest') }}</button>
        </div>
      </section>

      <section v-if="mode === 'add' && desk.goods.value.length" class="sec">
        <h3>{{ t('bk.sell_goods') }}</h3>
        <div class="goods">
          <div v-for="it in desk.goods.value" :key="it.id" class="g" data-testid="bk-goods">
            <span class="grow">{{ pick(it.name, it.name_en) }} <span class="muted">{{ m(it.price) }}</span></span>
            <button class="btn small" :disabled="!qtyOf(it.id)" @click="setQty(it.id, -1)">−</button><b>{{ qtyOf(it.id) }}</b>
            <button class="btn small" data-testid="bk-goods-plus" @click="setQty(it.id, 1)">+</button>
          </div>
        </div>
      </section>

      <section v-if="needsTime" class="sec">
        <h3>{{ t('bk.when') }}</h3>
        <div class="ox-chips days"><button v-for="d in days" :key="d" :class="{ on: d === day }" @click="day = d; time = ''">{{ dayLabel(d) }}</button></div>
        <div v-if="!asked.length" class="muted small">{{ t('bk.pick_first') }}</div>
        <div v-else-if="!times.length" class="muted small" data-testid="bk-no-times">{{ slots[0]?.full ? t('bk.full') : t('bk.closed_day') }}</div>
        <div v-else class="ox-chips times"><button v-for="x in times" :key="x" :class="{ on: x === time }" data-testid="bk-time" @click="time = x">{{ x }}</button></div>
        <label class="force"><input v-model="force" type="checkbox" /> {{ t('bk.force') }}</label>
      </section>

      <section v-if="estimate" class="sec est" data-testid="bk-estimate">
        <div v-for="(l, i) in estimate.lines" :key="i" class="kv"><span>{{ l.kind === 'service' ? hm(l.starts_at, tz) + ' ' : '' }}{{ pick(l.name, l.name_en) }}
          <small v-if="l.staff_name">· {{ l.staff_name }}<template v-if="l.chosen"> ({{ t('bk.chosen') }})</template></small><small v-if="l.room"> · {{ l.room }}</small></span>
          <span>{{ m(l.line_total) }}</span></div>
        <div v-if="estimate.totals.discount" class="kv promo"><span>{{ pick(estimate.totals.promotion_name, estimate.totals.promotion_name_en) }}</span><span>−{{ m(estimate.totals.discount) }}</span></div>
        <div class="kv tot"><span>{{ t('bk.estimate') }}</span><b data-testid="bk-total">{{ m(estimate.totals.total) }}</b></div>
        <div class="muted small">{{ t('bk.estimate_hint') }}</div>
      </section>

      <div class="foot"><button class="btn primary block" :disabled="!ready" data-testid="bk-go" @click="go">{{ t(`bk.go.${mode}`) }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.bks { max-width: 640px; }
.sec { display: grid; gap: 8px; padding: 10px 0; border-bottom: 1px solid var(--line, #eadfce); }
.sec h3 { margin: 0; font-size: 15px; }
.row2 { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.line { border: 1px solid var(--line, #eadfce); border-radius: 10px; padding: 10px; display: grid; gap: 8px; background: #fff; }
.lh { display: flex; align-items: center; gap: 8px; }
.lh b { flex: 1; }
.gsel { width: auto; }
.opts > span { margin-inline-end: 4px; }
.who small { color: var(--muted); }
.add { display: flex; gap: 8px; }
.add select { flex: 1; }
.goods { display: grid; gap: 6px; max-height: 220px; overflow: auto; }
.g { display: flex; align-items: center; gap: 8px; }
.g .grow { flex: 1; }
.days { flex-wrap: nowrap; overflow-x: auto; }
.force { font-size: 13px; color: var(--muted); display: flex; gap: 6px; align-items: center; }
.kv { display: flex; justify-content: space-between; gap: 10px; }
.kv small { color: var(--muted); }
.kv.promo { color: var(--brand); }
.kv.tot { font-size: 16px; }
.foot { padding-top: 12px; }
@media (max-width: 560px) { .row2 { grid-template-columns: 1fr; } }
</style>
