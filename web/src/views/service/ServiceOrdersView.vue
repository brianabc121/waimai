<script setup lang="ts">
// The back office's "服务订单" page (docs/ORDER_KIND_DESIGN.md §8.2, effect
// picture 03): a day's service orders by time, counts by state, filters by
// person, brand and words, and the order on the right. The brand is a filter
// like the goods orders' (docs/MULTI_BRAND_DESIGN.md §12), not a permission.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useLive } from '../../live'
import { isNavigationFailure, NavigationFailureType, onBeforeRouteLeave, useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
import { get } from '../../api'
import { money, t } from '../../i18n'
import { brandsHere, multiBrand, useBrandPick } from '../../brands'
import { latest } from '../../retry'
import { session } from '../../session'
import type { Order } from '../../types'
import { addDays, closedSvc, dayLabel, hm, serviceLines, svcStatusText, svcTone, todayIn, type ServiceDay } from '../../service'
import { useDesk } from './desk'
import BrandSeg from '../brands/BrandSeg.vue'
import BrandTag from '../brands/BrandTag.vue'
import ServiceOrderPanel from './ServiceOrderPanel.vue'
import StaffBookSheet from './StaffBookSheet.vue'

const route = useRoute(), router = useRouter()
const desk = useDesk()
const tz = ref(Intl.DateTimeFormat().resolvedOptions().timeZone)
const day = ref(String(route.query.day || ''))
const status = ref(''), staffId = ref(0), q = ref('')
const data = ref<ServiceDay | null>(null), error = ref('')
const picked = ref<number>(Number(route.query.o) || 0)
// only the last ask counts (review bea0966 F06…F11a-9)
const loads = latest()
async function load() {
  if (!session.branchId) return
  const mine = loads.next()
  const p = new URLSearchParams({ day: day.value, status: status.value, staff: String(staffId.value || ''), q: q.value.trim() })
  try {
    const d = await get<ServiceDay>(`${desk.base.value}/service-orders?${p}`)
    if (!mine()) return
    data.value = d
    tz.value = d.timezone || tz.value
    if (!day.value) day.value = d.day
    error.value = ''
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
onMounted(() => void desk.load())
useLive(() => `${desk.base.value}/events`, async () => {
  await load()
  if (error.value) throw new Error(error.value)
}, { quiet: true, told: true })
let typing = 0
watch([status, staffId], load)
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(load, 300) })
// Once another page is asked for, the address is no longer this page's to
// write: the day that comes with the first answer used to start a navigation
// of its own, which called off a click on the menu made while that answer was
// on its way, and the page stayed where it was (e2e/venues.cjs timed out so).
let leaving = false
onBeforeRouteLeave(() => { leaving = true })
onBeforeUnmount(router.afterEach((_to, _from, failure) => { if (isNavigationFailure(failure, NavigationFailureType.aborted)) leaving = false }))
const keep = (query: LocationQueryRaw) => { if (!leaving) void router.replace({ query }) }
watch(day, d => { keep({ ...route.query, day: d }); void load() })
watch(picked, id => { keep({ ...route.query, o: id || undefined }) })

const TILES = ['pending', 'booked', 'arrived', 'in_service', 'to_pay', 'done', 'closed']
const count = (s: string) => s === 'closed' ? (data.value?.counts.cancelled ?? 0) + (data.value?.counts.no_show ?? 0) : data.value?.counts[s] ?? 0
const { pick: brandFilter } = useBrandPick('service-orders', brandsHere, true)
const orders = computed(() => {
  const all = data.value?.orders ?? []
  return brandFilter.value && multiBrand() ? all.filter(o => o.brand_id === brandFilter.value) : all
})
const m = (o: Order) => money(o.totals.total, o.currency)
const people = computed(() => desk.staff.value.filter(s => s.active))
function changed(o: Order) {
  if (!data.value) return
  const i = data.value.orders.findIndex(x => x.id === o.id)
  if (i >= 0) data.value.orders[i] = o
  void load()
}
const sheet = ref<'' | 'new' | 'walkin'>('')
function booked(id: number) { sheet.value = ''; picked.value = id; void load() }
const today = computed(() => todayIn(tz.value))
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page" data-testid="svc-orders">
      <div class="ox-head">
        <div><h1>{{ t('ok.service_orders') }}</h1><p class="ox-sub">{{ t('bk.orders_sub') }}</p></div>
        <div class="ox-acts">
          <button class="btn" :aria-label="t('bk.prev_day')" @click="day = addDays(day || today, -1)">‹</button>
          <input v-model="day" type="date" class="day-in" data-testid="svc-day" />
          <button class="btn" :aria-label="t('bk.next_day')" @click="day = addDays(day || today, 1)">›</button>
          <button v-if="day !== today" class="btn" @click="day = today">{{ t('bk.today') }}</button>
          <router-link class="btn" to="/merchant/booking">{{ t('bk.cal.nav') }}</router-link>
          <button class="btn" data-testid="svc-walkin" @click="sheet = 'walkin'">{{ t('bk.walkin') }}</button>
          <button class="btn primary" data-testid="svc-new" @click="sheet = 'new'">+ {{ t('bk.new') }}</button>
        </div>
      </div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div v-if="data?.waiting" class="ox-tip" data-testid="svc-waiting">{{ t('bk.waiting_n', { n: data.waiting }) }}
        <button class="btn link" @click="status = 'pending'">{{ t('bk.see') }}</button></div>
      <div class="ox-stats tiles">
        <button v-for="s in TILES" :key="s" class="ox-stat" :class="{ on: status === s }" :data-testid="'svc-tile-' + s" @click="status = status === s ? '' : s">
          <span class="v">{{ count(s) }}</span><span class="l"><span class="ox-pill plain" :class="svcTone(s === 'closed' ? 'cancelled' : s)">{{ s === 'closed' ? t('bk.st.closed') : svcStatusText(s) }}</span></span></button>
      </div>
      <BrandSeg v-if="multiBrand()" v-model="brandFilter" :brands="brandsHere()" all class="svc-brands" data-testid="svc-brands" />
      <div class="ox-tools">
        <div class="ox-chips"><button :class="{ on: !staffId }" @click="staffId = 0">{{ t('bk.everyone') }}</button>
          <button v-for="s in people" :key="s.id" :class="{ on: staffId === s.id }" @click="staffId = s.id">{{ s.name }}</button></div>
        <div class="ox-search"><input v-model="q" :placeholder="t('bk.search')" data-testid="svc-search" /></div>
      </div>
      <div class="body" :class="{ open: !!picked }">
        <div class="ox-panel flush ox-scroll">
          <table class="data">
            <thead><tr><th>{{ t('bk.col.no') }}</th><th>{{ t('bk.col.time') }}</th><th>{{ t('bk.col.guest') }}</th><th>{{ t('bk.col.what') }}</th><th>{{ t('bk.col.status') }}</th><th class="right">{{ t('bk.col.amount') }}</th></tr></thead>
            <tbody>
              <tr v-for="o in orders" :key="o.id" :class="{ picked: picked === o.id }" data-testid="svc-row" :data-no="o.public_no" :data-time="hm(o.service?.starts_at, tz)" @click="picked = o.id">
                <td class="ox-code"><BrandTag v-if="multiBrand()" :name="o.brand_name" :color="o.brand_color" /> {{ o.public_no }}</td>
                <td class="nowrap">{{ hm(o.service?.starts_at, tz) }}–{{ hm(o.service?.ends_at, tz) }}</td>
                <td>{{ o.customer_name || t('bk.walkin_guest') }}<span v-if="o.member_no" class="muted small"> · {{ o.member_no }}</span></td>
                <td><div>{{ serviceLines(o).map(i => i.name).join(' + ') }}</div>
                  <div class="muted small">{{ [...new Set(serviceLines(o).map(i => (i.svc?.staff_name || '') + (i.svc?.staff_chosen ? ' ' + t('bk.chosen_tag') : '')))].join(' · ') }}</div></td>
                <td><span class="ox-pill" :class="svcTone(o.service?.status ?? '')">{{ svcStatusText(o.service?.status ?? '') }}</span></td>
                <td class="right ox-money">{{ closedSvc(o.service?.status ?? '') ? t('bk.no_money') : (o.service?.status === 'done' ? t('bk.paid') : t('bk.estimate')) + ' ' + m(o) }}</td>
              </tr>
              <tr v-if="!orders.length"><td colspan="6" class="ox-empty" data-testid="svc-empty">{{ t('bk.none', { day: dayLabel(day || today) }) }}</td></tr>
            </tbody>
          </table>
          <div class="ox-foot">{{ t('bk.closed_note') }}</div>
        </div>
        <ServiceOrderPanel v-if="picked" :id="picked" :key="picked" :desk="desk" :tz="tz" @changed="changed" @close="picked = 0" />
      </div>
    </div>
    <StaffBookSheet v-if="sheet" :desk="desk" :mode="sheet" :tz="tz" :currency="desk.store.value?.branch.currency ?? 'PHP'" @close="sheet = ''" @done="booked" />
  </div>
</template>

<style scoped>
.tiles { grid-template-columns: repeat(7, minmax(0, 1fr)); }
.tiles .ox-stat { cursor: pointer; text-align: start; font: inherit; }
.tiles .ox-stat.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); }
.body { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; align-items: start; }
.body.open { grid-template-columns: minmax(0, 1.5fr) minmax(320px, 1fr); }
tbody tr { cursor: pointer; }
.day-in { width: auto; }
.svc-brands { margin-bottom: 10px; }
@media (max-width: 1100px) { .tiles { grid-template-columns: repeat(4, minmax(0, 1fr)); } .body.open { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 860px) { .tiles { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
