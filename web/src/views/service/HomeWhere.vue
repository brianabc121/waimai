<script setup lang="ts">
// "上门到哪里" (docs/SERVICE_STORE_STYLE_DESIGN.md FD21): the first thing at a
// store that only comes to homes (家政、维修): whether it comes to the guest's
// address, the fee for coming and the first day. Their own address once signed
// in (kept with the page for the booking page, BookPick.addr), else the place
// chosen in the marketplace; with neither, what coming costs from and a way
// to choose. An area has no name for guests, only its fee.
import { computed, defineAsyncComponent, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { listAddresses, termsAt, usable, type Address } from '../../addresses'
import { customer, loadCustomer, loginRoute } from '../../customer'
import { money, t } from '../../i18n'
import { mall, mallAddressId, mallSpot, regionName } from '../../mall'
import { todayIn, type BookingSoon, type StoreBooking } from '../../service'
import type { Storefront } from '../../types'
import { useSoonDays } from './bookForm'
import type { BookPick } from './svcLook'
import { dayName } from './svcWords'

const AddressSheet = defineAsyncComponent(() => import('../AddressSheet.vue'))
const props = defineProps<{ store: Storefront; slug: string; soon: BookingSoon | null; info: StoreBooking | null; pick: BookPick; side?: boolean }>()
const route = useRoute(), router = useRouter()
/* eslint-disable vue/no-mutating-props -- the pick is shared by the blocks of the page */
const pk = props.pick
const br = computed(() => props.store.branch), m = (v: number) => money(v, br.value.currency)
const today = computed(() => todayIn(br.value.timezone))

const list = ref<Address[]>([]), signedIn = ref(false), sheet = ref(false), ready = ref(false)
const spot = ref<{ name: string; ok: boolean; fee: number } | null>(null), mine = ref(pk.addr)
async function load() {
  signedIn.value = !!(await loadCustomer().catch(() => false)) && customer.verified
  if (signedIn.value) {
    list.value = (await listAddresses(props.slug).catch(() => ({ addresses: [] as Address[] }))).addresses
    const there = (id: number | null) => list.value.find(a => a.id === id)
    take(there(pk.addr) ?? there(mallAddressId()) ?? list.value.find(usable) ?? list.value[0])
  }
  const at = mallSpot()
  if (!mine.value && at) {
    const r = await termsAt(props.slug, at.lat, at.lng).catch(() => null)
    if (r) spot.value = { name: mall.loc?.name || regionName(mall.loc?.region), ok: r.deliverable, fee: r.fee }
  }
  ready.value = true
}
onMounted(load)
// an address the store does not come to is shown, and never booked with
function take(a?: Address) { mine.value = a?.id ?? 0; pk.addr = a && usable(a) ? a.id : 0; sheet.value = false }
function changed(l: Address[]) { list.value = l; take(l.find(a => a.id === mine.value)) }
const at = computed(() => {
  const a = list.value.find(x => x.id === mine.value)
  return a ? { name: [a.place_name, a.unit].filter(Boolean).join(' · '), ok: usable(a), fee: a.delivery?.fee ?? 0 } : spot.value
})
function choose() { if (signedIn.value) sheet.value = true; else void router.push(loginRoute(route.fullPath, props.slug)) }

const { first } = useSoonDays(() => ({ ...props, timezone: br.value.timezone }))
const soonest = computed(() => first.value ? t('bk.p.soonest', { when: `${dayName(first.value.day, today.value)} ${first.value.first}` }) : props.soon?.days.length ? t('bk.s.week_full') : '')
const fee = (v: number) => v ? t('bk.h.fee', { amt: m(v) }) : t('bk.h.no_fee')
const from = computed(() => { const f = props.info?.settings.home_fee; return !f ? '' : f[0] === f[1] ? fee(f[0]) : t('bk.h.fee_from', { amt: m(f[0]) }) })
const shop = computed(() => br.value.lat != null && br.value.lng != null ? { lat: br.value.lat, lng: br.value.lng, name: br.value.name, country: br.value.country_code } : null)
</script>

<template>
  <section class="hw" :class="{ narrow: side }" data-testid="home-where" data-help="svc-where">
    <header><h3>{{ t('bk.h.where') }}</h3><button v-if="at" type="button" class="all" data-testid="home-change" @click="choose">{{ t(signedIn ? 'bk.h.change' : 'hv.pick_address') }} ›</button></header>
    <div v-if="!ready" class="box wait" aria-hidden="true"></div>
    <div v-else-if="at" class="box" :class="at.ok ? 'ok' : 'no'" data-testid="home-at" :data-ok="at.ok">
      <i aria-hidden="true">{{ at.ok ? '✓' : '!' }}</i>
      <span><b v-if="at.name">{{ at.name }}</b><small v-if="at.ok">{{ [t('bk.h.can'), fee(at.fee), soonest].filter(Boolean).join(' · ') }}</small><small v-else>{{ t('bk.h.cannot') }}</small></span></div>
    <div v-else class="box ask" data-testid="home-area">
      <span><b>{{ t('bk.h.look') }}</b><small>{{ [from, soonest].filter(Boolean).join(' · ') }}</small></span>
      <button type="button" class="go" data-testid="home-pick" @click="choose">{{ t('hv.pick_address') }}</button></div>
    <AddressSheet v-if="sheet" :slug="slug" :currency="br.currency" :selected="pk.addr" :shop="shop" :country="br.country_code" :fields="br.contact_fields" :start-new="!list.length" @select="take" @changed="changed" @close="sheet = false" />
  </section>
</template>

<style scoped>
header { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; margin-bottom: 8px; }
h3 { margin: 0; font-size: 15px; } .narrow h3 { font-size: 14px; }
.all { border: 0; background: none; padding: 0; font: inherit; font-size: 12.5px; color: var(--muted); cursor: pointer; white-space: nowrap; }
.box { display: flex; align-items: center; gap: 10px; border: 1px solid #e3d3bb; background: #fffdf9; border-radius: 12px; padding: 10px 12px; min-height: 58px; }
.box span { flex: 1; min-width: 0; } .box b { display: block; font-size: 14.5px; overflow-wrap: anywhere; } .box small { display: block; font-size: 12.5px; line-height: 1.5; color: var(--muted); }
.ok { border-color: #bfe0cd; background: #eff8f2; } .no { border-color: #f0d9a8; background: #fff7e3; }
.box i { flex: none; font-style: normal; font-weight: 800; font-size: 16px; color: #1f7a3f; } .no i { color: #8a5a10; }
.wait { background: #f3e6d2; border-color: transparent; opacity: .6; }
.go { flex: none; border: 1.3px solid var(--brand); background: #fff; color: var(--brand); border-radius: 999px; padding: 5px 14px; font: inherit; font-size: 13.5px; font-weight: 600; cursor: pointer; }
.narrow .ask { flex-wrap: wrap; } .narrow .go { width: 100%; }
</style>
