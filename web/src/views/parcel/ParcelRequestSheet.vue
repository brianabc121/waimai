<script setup lang="ts">
// 代客申请打包 (docs/PARCEL_DESIGN.md §5.5): a customer says on WeChat "send
// these"; the store picks the member by mark, ticks their parcels in stock,
// the line, how they get it (a pickup point, or delivered to an address
// pinned on the map), the extras, and asks to pack for them.
import { computed, onMounted, ref, watch } from 'vue'
import { get, post } from '../../api'
import { money, t } from '../../i18n'
import { currentRole } from '../../session'
import PlaceDesk from '../PlaceDesk.vue'
import type { Picked } from '../../picked'
import '../service/homeStrings'
import { extraName, goodsText, kg, lineName, parcelBase, perText, type MarkHint, type ParcelExtra, type ParcelLine, type ParcelPoint, type ParcelView } from '../../parcel'

const props = defineProps<{ lines: ParcelLine[] }>()
const emit = defineEmits<{ close: []; done: [orderId: number] }>()
const cur = computed(() => currentRole()?.currency ?? 'PHP')
const markQ = ref(''), hints = ref<MarkHint[]>([]), member = ref<MarkHint | null>(null)
const parcels = ref<ParcelView[]>([]), chosen = ref<number[]>([])
const points = ref<ParcelPoint[]>([]), extras = ref<ParcelExtra[]>([])
const f = ref({ line_id: 0, how: 'pickup', point_id: 0, address: '', unit: '', lat: null as number | null, lng: null as number | null, extra_ids: [] as number[],
  insure: false, note: '', staff_note: '' })
const error = ref(''), busy = ref(false), picking = ref(false)
onMounted(async () => {
  const b = parcelBase()
  points.value = (await get<{ points: ParcelPoint[] }>(`${b}/points`).catch(() => ({ points: [] }))).points.filter(p => p.active)
  extras.value = (await get<{ extras: ParcelExtra[] }>(`${b}/extras`).catch(() => ({ extras: [] }))).extras.filter(x => x.active)
  f.value.point_id = points.value[0]?.id ?? 0
  if (!points.value.length) f.value.how = 'delivery'
  f.value.line_id = props.lines.find(l => l.active)?.id ?? 0
})
let hinting = 0
watch(markQ, m => {
  // another mark typed: the member chosen and their parcels go (review 5b80f72 F08-15)
  if (member.value && m.trim() !== member.value.mark) { member.value = null; parcels.value = []; chosen.value = [] }
  clearTimeout(hinting)
  if (m.trim().length < 3) { hints.value = []; return }
  hinting = window.setTimeout(async () => {
    hints.value = (await get<{ marks: MarkHint[] }>(`${parcelBase()}/marks?q=${encodeURIComponent(m.trim())}`).catch(() => ({ marks: [] }))).marks
  }, 200)
})
async function choose(h: MarkHint) {
  member.value = h; hints.value = []; markQ.value = h.mark
  const all = (await get<{ parcels: ParcelView[] }>(`${parcelBase()}/parcels?view=stored&q=${encodeURIComponent(h.mark)}`).catch(() => ({ parcels: [] }))).parcels
  if (member.value !== h) return
  parcels.value = all.filter(p => p.member_id === h.member_id && p.status === 'stored')
  chosen.value = parcels.value.map(p => p.id)
}
const toggle = (list: number[], id: number) => { const i = list.indexOf(id); i < 0 ? list.push(id) : list.splice(i, 1) }
const line = computed(() => props.lines.find(l => l.id === f.value.line_id))
const lineExtras = computed(() => extras.value.filter(x => !x.line_ids.length || x.line_ids.includes(f.value.line_id)))
function pinned(p: Picked) {
  f.value.lat = p.lat; f.value.lng = p.lng
  if (!f.value.address) f.value.address = p.address || p.name
  picking.value = false
}
const ready = computed(() => !!member.value && chosen.value.length > 0 && !!f.value.line_id
  && (f.value.how === 'pickup' ? !!f.value.point_id : !!f.value.address.trim() && f.value.lat != null))
async function submit() {
  if (!ready.value || !member.value) return
  busy.value = true; error.value = ''
  try {
    const x = f.value
    const r = await post<{ order_id: number; public_no: string }>(`${parcelBase()}/members/${member.value.member_id}/request`, {
      parcel_ids: chosen.value, line_id: x.line_id, how: x.how, point_id: x.how === 'pickup' ? x.point_id : 0,
      address: x.how === 'delivery' ? x.address.trim() : '', unit: x.unit.trim(), lat: x.how === 'delivery' ? x.lat : null, lng: x.how === 'delivery' ? x.lng : null,
      extra_ids: x.extra_ids.filter(id => lineExtras.value.some(e => e.id === id)), insure: x.insure && !!line.value?.insure_bp,
      note: x.note.trim(), staff_note: x.staff_note.trim(), source: 'wechat',
    })
    emit('done', r.order_id)
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="ask-sheet">
      <div class="sheet-head row between"><b>{{ t('jy.o.for_member') }}</b><button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="sheet-body">
        <label class="field"><span>{{ t('jy.o.req.mark') }} <i class="muted">{{ t('jy.d.mark_hint') }}</i></span>
          <input v-model="markQ" maxlength="20" autocomplete="off" data-testid="ask-mark" /></label>
        <div v-if="hints.length" class="hints">
          <button v-for="h in hints" :key="h.member_id" type="button" class="btn small" data-testid="ask-hint" @click="choose(h)">{{ h.mark }} · {{ h.name }} · ****{{ h.phone4 }}</button>
        </div>
        <template v-if="member">
          <p v-if="!parcels.length" class="muted">{{ t('jy.o.req.none') }}</p>
          <label v-for="p in parcels" :key="p.id" class="check"><input type="checkbox" :checked="chosen.includes(p.id)" @change="toggle(chosen, p.id)" />
            <span><b class="mono">…{{ p.tracking.slice(-6) }}</b> · {{ kg(p.weight_g) }}<template v-if="p.goods_type"> · {{ goodsText(p.goods_type) }}</template><template v-if="p.shelf"> · {{ p.shelf }}</template></span></label>
          <label class="field"><span>{{ t('jy.line') }}</span>
            <select v-model.number="f.line_id" data-testid="ask-line"><option v-for="l in lines.filter(x => x.active)" :key="l.id" :value="l.id">{{ lineName(l) }}</option></select></label>
          <div class="field"><span class="lbl">{{ t('jy.c.p.how') }}</span>
            <div class="row wrap">
              <label class="check"><input v-model="f.how" type="radio" value="pickup" :disabled="!points.length" />{{ t('jy.how.pickup') }}</label>
              <label class="check"><input v-model="f.how" type="radio" value="delivery" data-testid="ask-delivery" />{{ t('jy.how.delivery') }}</label>
            </div></div>
          <label v-if="f.how === 'pickup'" class="field"><span>{{ t('jy.o.req.pick_point') }}</span>
            <select v-model.number="f.point_id"><option v-for="p in points" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
          <template v-else>
            <label class="field"><span>{{ t('jy.o.req.address') }}</span><input v-model="f.address" maxlength="200" data-testid="ask-address" /></label>
            <div class="row"><input v-model="f.unit" maxlength="60" :placeholder="t('hv.b.unit')" class="grow" />
              <button type="button" class="btn small" data-testid="ask-pin" @click="picking = true">{{ t('jy.o.req.pin') }}</button>
              <span v-if="f.lat != null" class="tag ok">{{ t('hv.b.pinned') }}</span></div>
          </template>
          <template v-if="lineExtras.length">
            <div class="muted small top">{{ t('jy.c.p.extras') }}</div>
            <label v-for="x in lineExtras" :key="x.id" class="check"><input type="checkbox" :checked="f.extra_ids.includes(x.id)" @change="toggle(f.extra_ids, x.id)" />
              {{ extraName(x) }} · {{ money(x.price, cur) }} {{ perText(x.per) }}</label>
          </template>
          <label v-if="line?.insure_bp" class="check"><input v-model="f.insure" type="checkbox" />{{ t('jy.c.p.insure') }}</label>
          <label class="field top"><span>{{ t('jy.o.req.note') }}</span><input v-model="f.note" maxlength="200" /></label>
          <label class="field"><span>{{ t('jy.o.req.staff_note') }}</span><input v-model="f.staff_note" maxlength="200" /></label>
        </template>
        <div v-if="error" class="banner bad">{{ error }}</div>
      </div>
      <div class="sheet-foot row"><span class="grow"></span>
        <button class="btn primary" :disabled="!ready || busy" data-testid="ask-submit" @click="submit">{{ t('jy.o.req.submit') }}</button></div>
    </div>
    <div v-if="picking" class="sheet-mask" @click.self="picking = false">
      <div class="sheet center wide map"><PlaceDesk :slug="currentRole()?.slug" :currency="cur" keepable :start="f.lat != null ? { lat: f.lat, lng: f.lng! } : null"
        @done="pinned" @close="picking = false" /></div>
    </div>
  </div>
</template>

<style scoped>
.wide { max-width: 640px; }
.map { height: 80vh; }
.hints { display: flex; flex-wrap: wrap; gap: 6px; margin: -6px 0 10px; }
.field .lbl { display: block; font-size: 13px; color: var(--muted); margin-bottom: 4px; }
.mono { font-family: ui-monospace, Menlo, monospace; }
.top { margin-top: 10px; }
</style>
