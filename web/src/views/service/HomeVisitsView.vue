<script setup lang="ts">
// The day's home visits (上门行程, docs/SERVICE_DESIGN.md §5.9, effect
// picture 08): calls for help still open on top (the person's or the
// customer's, with where they were), then each visit by time: the address
// and a map, who goes, and where they are on the way (not left yet, on the
// way since, arrived and how near the address). The order itself opens on
// the service orders page.
import { computed, ref, watch } from 'vue'
import { useLive } from '../../live'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../../api'
import { t } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { latest } from '../../retry'
import { session } from '../../session'
import type { Order } from '../../types'
import { addDays, dayLabel, hm, mapLink, serviceLines, svcStatusText, svcTone, type HelpCall, type HomeDay } from '../../service'
import './svcStrings'
import './homeStrings'

const route = useRoute(), router = useRouter()
const base = computed(() => `/merchant/branches/${session.branchId}`)
const data = ref<HomeDay | null>(null), error = ref(''), busy = ref(0)
const day = ref(String(route.query.day || '')), today = ref('')
// only the last ask counts (review bea0966 F06…F11a-9)
const loads = latest()
async function load() {
  if (!session.branchId) return
  const mine = loads.next()
  try {
    const d = await get<HomeDay>(`${base.value}/home-day?day=${day.value}`)
    if (!mine()) return
    data.value = d
    if (!today.value) today.value = d.day
    if (!day.value) day.value = d.day
    error.value = ''
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
useLive(() => `${base.value}/events`, async () => {
  await load()
  if (error.value) throw new Error(error.value)
}, { quiet: true, told: true })
watch(day, d => { void router.replace({ query: { ...route.query, day: d } }); void load() })

const orders = computed(() => data.value?.orders ?? [])
const open = computed(() => (data.value?.help ?? []).filter(h => !h.handled_at))
const done = computed(() => (data.value?.help ?? []).filter(h => h.handled_at))
const tz = (o: Order) => o.timezone
const people = (o: Order) => [...new Set(serviceLines(o).map(i => i.svc?.staff_name).filter(Boolean))].join('、') || t('bk.store_pick')
const tripOf = (o: Order) => o.service?.trips ?? []
// where the visit is on the way: not left, on the way, there
function wayText(o: Order) {
  const ts = tripOf(o)
  if (!ts.length) return ['booked', 'pending'].includes(o.service?.status ?? '') ? t('hv.d.not_left') : ''
  return ts.map(x => x.arrived_at ? t('hv.d.there', { name: x.staff_name, time: hm(x.arrived_at, o.timezone), m: x.arrived_m ?? 0 })
    : t('hv.d.on_way', { name: x.staff_name, time: hm(x.departed_at, o.timezone) })).join(' · ')
}
const late = (o: Order) => o.service?.status === 'booked' && !tripOf(o).length && Date.now() > new Date(o.service.starts_at).getTime() - (data.value?.trip ?? 30) * 60000

async function handle(h: HelpCall) {
  const note = prompt(t('hv.d.handle_ask'), '')
  if (note === null) return
  busy.value = h.id; error.value = ''
  try { await post(`${base.value}/home-help/${h.id}/handle`, { note }); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = 0
}
const whoCalled = (h: HelpCall) => h.side === 'staff' ? t('hv.d.by_staff', { name: h.staff_name }) : t('hv.d.by_customer', { name: h.customer || t('bk.walkin_guest') })
// the time of a call, in the store's time
const when = (h: HelpCall) => hm(h.created_at, h.timezone)
</script>

<template>
  <div class="page ox-page" data-testid="home-visits">
    <div class="ox-head">
      <div><h1>{{ t('hv.d.title') }}</h1><p class="ox-sub">{{ t('hv.d.sub', { n: data?.trip ?? 30 }) }}</p></div>
      <div class="ox-acts">
        <button class="btn" :aria-label="t('bk.prev_day')" @click="day = addDays(day || today, -1)">‹</button>
        <input v-model="day" type="date" class="day-in" data-testid="hv-day" />
        <button class="btn" :aria-label="t('bk.next_day')" @click="day = addDays(day || today, 1)">›</button>
        <button v-if="day !== today" class="btn" @click="day = today">{{ t('bk.today') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <!-- calls for help: they come first -->
    <div v-for="h in open" :key="h.id" class="sos" data-testid="hv-help" :data-side="h.side">
      <div class="row between"><b>{{ t('hv.d.help_title') }} · {{ whoCalled(h) }}</b><span class="small">{{ when(h) }}</span></div>
      <div class="small">{{ h.public_no }} · {{ h.address }}</div>
      <div v-if="h.note" class="small">“{{ h.note }}”</div>
      <div class="row acts">
        <a v-if="mapLink(h.lat, h.lng)" class="btn small" :href="mapLink(h.lat, h.lng)" target="_blank" rel="noopener">{{ t('hv.d.where_now') }} ›</a>
        <router-link class="btn small" :to="{ path: '/merchant/service-orders', query: { o: h.order_id, day } }">{{ t('hv.d.order') }}</router-link>
        <span class="grow"></span>
        <button class="btn small primary" :disabled="busy === h.id" data-testid="hv-handle" @click="handle(h)">{{ t('hv.d.handled') }}</button>
      </div>
    </div>

    <div class="ox-panel flush ox-scroll">
      <table class="data">
        <thead><tr><th>{{ t('bk.col.time') }}</th><th>{{ t('bk.col.guest') }}</th><th>{{ t('hv.d.col_where') }}</th><th>{{ t('bk.col.what') }}</th><th>{{ t('hv.d.col_way') }}</th><th>{{ t('bk.col.status') }}</th></tr></thead>
        <tbody>
          <tr v-for="o in orders" :key="o.id" data-testid="hv-row" :data-no="o.public_no">
            <td class="nowrap"><b>{{ hm(o.service?.starts_at, tz(o)) }}</b>–{{ hm(o.service?.ends_at, tz(o)) }}</td>
            <td>{{ o.customer_name }}<div class="muted small">{{ shopPhone(o.contact_phone || o.customer_phone) }}</div></td>
            <td>{{ o.address_line }}<template v-if="o.address_unit"> · {{ o.address_unit }}</template>
              <div v-if="o.address_note" class="muted small">{{ o.address_note }}</div>
              <a v-if="mapLink(o.dest_lat, o.dest_lng)" class="small nav" :href="mapLink(o.dest_lat, o.dest_lng)" target="_blank" rel="noopener">{{ t('hv.navigate') }} ›</a></td>
            <td><div>{{ serviceLines(o).map(i => i.name).join(' + ') }}</div><div class="muted small">{{ people(o) }}</div></td>
            <td :class="{ warn: late(o) }" data-testid="hv-way">{{ wayText(o) }}<div v-if="late(o)" class="small">{{ t('hv.d.late') }}</div>
              <div v-if="o.service?.help_open" class="small red">{{ t('hv.d.help_n', { n: o.service.help_open }) }}</div></td>
            <td><span class="ox-pill" :class="svcTone(o.service?.status ?? '')">{{ svcStatusText(o.service?.status ?? '') }}</span>
              <div><router-link class="small" :to="{ path: '/merchant/service-orders', query: { o: o.id, day } }">{{ t('hv.d.order') }} ›</router-link></div></td>
          </tr>
          <tr v-if="!orders.length"><td colspan="6" class="ox-empty" data-testid="hv-empty">{{ t('hv.d.none', { day: dayLabel(day || today) }) }}</td></tr>
        </tbody>
      </table>
    </div>

    <details v-if="done.length" class="ox-panel">
      <summary>{{ t('hv.d.handled_list', { n: done.length }) }}</summary>
      <div v-for="h in done" :key="h.id" class="small hd">{{ when(h) }} · {{ h.public_no }} · {{ whoCalled(h) }}<template v-if="h.note"> “{{ h.note }}”</template>
        → {{ t('hv.d.by_' + h.handled_by) }}<template v-if="h.handle_note">：{{ h.handle_note }}</template></div>
    </details>
  </div>
</template>

<style scoped>
.day-in { width: auto; }
.sos { border: 1px solid #f3b8b1; background: #fde8e6; color: #7a1d12; border-radius: 12px; padding: 10px 12px; display: grid; gap: 4px; }
.sos .acts { gap: 6px; margin-top: 4px; }
td.warn { color: #9a5b00; }
.red { color: #b42318; }
.nav { margin-inline-start: 6px; white-space: nowrap; }
.hd { padding: 4px 0; border-bottom: 1px dashed var(--line); }
summary { cursor: pointer; }
</style>
