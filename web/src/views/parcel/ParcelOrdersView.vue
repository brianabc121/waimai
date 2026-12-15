<script setup lang="ts">
// 集运单 and 打包台 (docs/PARCEL_DESIGN.md §5.4–§5.5, effect picture 07):
// the shipments by state, searched by number, mark or phone, and the one
// picked on the right. The packing page is the same list opened on the
// shipments waiting to be packed, oldest first.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { money, t, whenText } from '../../i18n'
import { can } from '../../session'
import type { Order } from '../../types'
import { lineName, parcelBase, type ParcelLine } from '../../parcel'
import ParcelOrderPanel from './ParcelOrderPanel.vue'
import ParcelRequestSheet from './ParcelRequestSheet.vue'

const props = defineProps<{ pack?: boolean }>()
const route = useRoute(), router = useRouter()
const VIEWS = ['requested', 'quoted', 'ready', 'returns', 'transit', 'arrived', 'done', 'cancelled', 'all'] as const
const view = ref<string>(VIEWS.includes(route.query.view as never) ? String(route.query.view) : props.pack ? 'requested' : 'all')
const q = ref(''), list = ref<Order[]>([]), lines = ref<ParcelLine[]>([]), error = ref('')
const picked = ref<number>(Number(route.query.o) || 0)
async function load() {
  try {
    list.value = (await get<{ orders: Order[] }>(`${parcelBase()}/shipments?view=${view.value}&q=${encodeURIComponent(q.value.trim())}`)).orders
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
// the polling starts before anything is awaited, so leaving the page
// before the first answers stops it too (review 5b80f72 F08-14)
let timer = 0
onMounted(async () => {
  timer = window.setInterval(load, 30000)
  lines.value = (await get<{ lines: ParcelLine[] }>(`${parcelBase()}/lines`).catch(() => ({ lines: [] }))).lines
  await load()
})
onBeforeUnmount(() => clearInterval(timer))
watch(view, v => { void router.replace({ query: { ...route.query, view: v } }); void load() })
let typing = 0
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(load, 300) })
watch(picked, id => { void router.replace({ query: { ...route.query, o: id || undefined } }) })
function changed(o: Order) { const i = list.value.findIndex(x => x.id === o.id); if (i >= 0) list.value[i] = o }
const state = (o: Order) => o.parcel?.expired ? t('jy.ss.expired') : o.parcel?.status === 'returned' ? t('jy.ps.returned')
  : ['picked_up', 'delivered'].includes(o.fulfillment_status) ? t('jy.ss.done') : t('jy.ss.' + (o.parcel?.status ?? ''))
const asking = ref(false)
const mayAsk = computed(() => can('parcel.pack', 'warehouse'))
function asked(id: number) { asking.value = false; view.value = 'requested'; picked.value = id; void load() }
</script>

<template>
  <div class="page ox-page" :data-testid="pack ? 'parcel-pack' : 'parcel-orders'">
    <div class="ox-head">
      <div><h1>{{ t(pack ? 'jy.p.title' : 'jy.o.title') }}</h1><p class="ox-sub">{{ t(pack ? 'jy.p.sub' : 'jy.o.sub') }}</p></div>
      <div class="ox-acts"><button v-if="mayAsk" class="btn primary" data-testid="ask-for-member" @click="asking = true">{{ t('jy.o.for_member') }}</button></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-tools">
      <div class="ox-chips"><button v-for="v in VIEWS" :key="v" :class="{ on: view === v }" :data-view="v" @click="view = v">{{ t('jy.o.v.' + v) }}</button></div>
      <label class="ox-search"><input v-model="q" type="search" maxlength="40" :placeholder="t('jy.o.search')" data-testid="ship-search" /></label>
    </div>
    <div class="ox-split" :class="{ one: !picked }">
      <div class="ox-panel flush ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('jy.o.col.no') }}</th><th>{{ t('jy.o.col.who') }}</th><th>{{ t('jy.o.col.what') }}</th><th>{{ t('jy.o.col.state') }}</th><th class="right">{{ t('jy.o.col.total') }}</th></tr></thead>
          <tbody>
            <tr v-for="o in list" :key="o.id" class="click" :class="{ on: picked === o.id }" data-testid="ship-row" :data-no="o.public_no" @click="picked = o.id">
              <td><b>{{ o.public_no }}</b><div class="muted small">{{ whenText(o.created_at, o.timezone) }}</div></td>
              <td>{{ o.parcel?.mark }}<div class="muted small">{{ o.customer_name }}</div></td>
              <td>{{ t('jy.parcels_n', { n: o.parcel?.parcels.length ?? 0 }) }}<template v-if="o.parcel?.boxes.length"> · {{ t('jy.boxes_n', { n: o.parcel.boxes.length }) }}</template>
                <div v-if="o.parcel?.kind === 'return'" class="muted small">{{ t('jy.as.o.title') }}</div>
                <div v-else class="muted small">{{ lineName(o.parcel?.line) }} · {{ t(o.service_type === 'pickup' ? 'jy.how.pickup' : 'jy.how.delivery') }}</div></td>
              <td><span class="ox-pill" :class="o.parcel?.expired || o.acceptance_status === 'cancelled' ? 'bad' : o.parcel?.status === 'requested' ? 'warn' : 'info'">{{ state(o) }}</span>
                <div v-if="o.parcel?.pay_claim" class="small warn-t">{{ t('s.parcel_checking') }}</div></td>
              <td class="right">{{ o.parcel?.status === 'requested' ? '—' : money(o.totals.total, o.currency) }}</td>
            </tr>
            <tr v-if="!list.length"><td colspan="5" class="ox-empty" data-testid="ship-empty">{{ t('jy.o.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <ParcelOrderPanel v-if="picked" :id="picked" :key="picked" :lines="lines" @changed="changed" @close="picked = 0" />
    </div>
    <ParcelRequestSheet v-if="asking" :lines="lines" @close="asking = false" @done="asked" />
  </div>
</template>

<style scoped>
.ox-split.one { grid-template-columns: 1fr; }
tr.click { cursor: pointer; } tr.on td { background: var(--pink); }
.warn-t { color: #a15c07; }
</style>
