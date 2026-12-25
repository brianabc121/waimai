<script setup lang="ts">
// Starting a group order in a group customers made (docs/USER_GROUP_DESIGN.md
// §11.2 step 1): the store (one the starter keeps or ordered from, or the
// one whose card was just copied), delivery to one of the starter's own
// addresses or pickup, how long it takes goods, and a line for the group.
// On a store's page (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX1) the store is
// that one; there and in a group the starter says who pays (FX9): they pay
// and the others give them their part, or they treat everyone, with the
// most each may add.
import { computed, onMounted, ref, watch } from 'vue'
import { listAddresses, type Address } from '../../addresses'
import { currentClip } from '../../cardClip'
import type { CardView } from '../../cards'
import { amountMinor } from '../../amountText'
import { t } from '../../i18n'
import { GORDER_MINUTES, GORDER_NOTE_MAX, gorderError, type GOrderIn, type GOrderOpen } from '../../groupOrders'
import { ownPollStores } from '../../ownPolls'
import './opf.css'

interface Fixed { id: number; name: string; pic?: string; delivery: boolean; pickup: boolean }
const props = defineProps<{ busy?: boolean; error?: string; fixed?: Fixed | null; mine?: GOrderOpen[] }>()
const emit = defineEmits<{ send: [p: GOrderIn]; close: [] }>()

interface Store { id: number; name: string; pic?: string; delivery: boolean; pickup: boolean }
const store = ref<Store | null>(null)
const service = ref<'delivery' | 'pickup'>('delivery')
const addressId = ref<number | null>(null)
const minutes = ref(30)
const note = ref('')
const treat = ref(false)
const capText = ref('')
const wrong = ref('')
watch([store, service, addressId, note, treat, capText], () => { wrong.value = '' })
// the cap as typed, in hundredths as every amount is, whatever the store's
// money shows (a cap of 20000 kyat went out as 200: review d70f746 F19-1);
// 0 for none typed, null for one that says no amount, or nothing of it
function capOf(): number | null {
  if (!capText.value.trim()) return 0
  return amountMinor(capText.value) || null
}

const asStore = (v: { id: number; name?: string; pic?: string; logo?: string; delivery?: boolean; pickup?: boolean }): Store =>
  ({ id: v.id, name: v.name ?? '', pic: v.logo || v.pic, delivery: v.delivery !== false, pickup: v.pickup !== false })
function take(s: Store) { picking.value = false; put(s) }
function put(s: Store) {
  store.value = s
  if (service.value === 'delivery' && !s.delivery) service.value = 'pickup'
  if (service.value === 'pickup' && !s.pickup) service.value = 'delivery'
}

// the stores to pick from; the store whose card was copied in the last half hour comes first
const picking = ref(false)
const stores = ref<Store[] | null>(null)
const copied = ref<Store | null>(null)
async function openStores() {
  picking.value = true
  if (stores.value) return
  try { stores.value = (await ownPollStores()).stores.map((v: CardView) => asStore(v)) } catch (e) { stores.value = []; wrong.value = gorderError(e) }
}
// a copied card says nothing of how the store hands over: the list does,
// when the store is in it (review d70f746 F19-24)
const known = (s: Store) => stores.value?.find(x => x.id === s.id) ?? s
// picked before the list was there
watch(stores, () => { if (store.value && !props.fixed) put(known(store.value)) })
const offered = computed(() => [...(copied.value ? [known(copied.value)] : []), ...(stores.value ?? []).filter(s => s.id !== copied.value?.id)])

// the starter's own addresses
const addresses = ref<Address[] | null>(null)
// not read is not none (review d70f746 F19-23)
const noList = ref(false)
async function readAddresses() {
  noList.value = false
  const r = await listAddresses().catch(() => null)
  if (!r) { noList.value = true; return }
  addresses.value = r.addresses
  addressId.value = (r.addresses.find(a => a.is_default) ?? r.addresses[0])?.id ?? null
}
const line = (a: Address) => [a.place_name, a.unit].filter(Boolean).join(' · ') || a.place_address
onMounted(async () => {
  if (props.fixed) take({ ...props.fixed })
  const c = currentClip()
  if (c && c.card.k === 'store') copied.value = { id: c.card.id, name: c.name, pic: c.pic, delivery: true, pickup: true }
  await readAddresses()
})

function submit() {
  wrong.value = ''
  if (!store.value) { wrong.value = t('ug.go.need_store'); return }
  if (service.value === 'delivery' && !addressId.value) { wrong.value = t(noList.value ? 'load_failed' : addresses.value?.length ? 'ug.go.need_address' : 'ug.go.no_address'); return }
  const cap = treat.value ? capOf() : 0
  if (cap == null) { wrong.value = t('ug.go.cap_bad'); return }
  emit('send', { store: store.value.id, service_type: service.value, address_id: service.value === 'delivery' ? addressId.value : null,
    minutes: minutes.value, note: note.value.trim(), treat: treat.value, cap })
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <!-- the stores to pick from -->
    <div v-if="picking" class="sheet opf" role="dialog" :aria-label="t('ug.go.stores_title')" data-testid="gorder-stores">
      <div class="sheet-head row between"><b>{{ t('ug.go.stores_title') }}</b><button type="button" class="btn link" @click="picking = false">{{ t('close') }}</button></div>
      <div class="opf-body">
        <p v-if="!stores" class="small muted">…</p>
        <p v-else-if="!offered.length" class="small muted" data-testid="gorder-stores-none">{{ t('ug.go.stores_none') }}</p>
        <button v-for="s in offered" :key="s.id" type="button" class="opf-store" :class="{ on: store?.id === s.id }" data-testid="gorder-store" @click="take(s)">
          <img v-if="s.pic" :src="s.pic" alt="" loading="lazy" /><span v-else class="opf-ph">{{ [...s.name][0] }}</span>
          <span class="tx">{{ s.name }}</span><i aria-hidden="true">{{ store?.id === s.id ? '✓' : '' }}</i>
        </button>
      </div>
    </div>

    <form v-else class="sheet opf" role="dialog" :aria-label="t('ug.go.new')" data-testid="gorder-form" @submit.prevent="submit">
      <div class="sheet-head row between"><b>{{ t('ug.go.new') }}</b><button type="button" class="btn link" @click="emit('close')">{{ t('close') }}</button></div>
      <div class="opf-body">
        <span class="opf-l">{{ t('ug.go.store') }}</span>
        <div class="opf-row">
          <span v-if="store" class="opf-card" data-testid="gorder-picked"><img v-if="store.pic" :src="store.pic" alt="" /><span v-else class="opf-ph">{{ [...store.name][0] }}</span><span class="tx">{{ store.name }}</span></span>
          <button v-if="!fixed" type="button" class="btn small" data-testid="gorder-pick" @click="openStores">🏪 {{ t(store ? 'ug.go.store_change' : 'ug.go.store_pick') }}</button>
        </div>
        <span class="opf-l">{{ t('ug.go.how') }}</span>
        <div class="opf-hours" role="radiogroup" :aria-label="t('ug.go.how')">
          <button v-for="s in (['delivery', 'pickup'] as const)" :key="s" type="button" role="radio" :aria-checked="service === s" :class="{ on: service === s }"
            :disabled="!!store && !store[s]" data-testid="gorder-way" :data-way="s" @click="service = s">{{ t('ug.go.way_' + s) }}</button>
        </div>
        <template v-if="service === 'delivery'">
          <span class="opf-l">{{ t('ug.go.where') }}</span>
          <p v-if="noList" class="small" data-testid="gorder-address-failed">{{ t('load_failed') }} <button type="button" class="btn link small" @click="readAddresses">{{ t('retry') }}</button></p>
          <p v-else-if="addresses && !addresses.length" class="small muted" data-testid="gorder-no-address">{{ t('ug.go.no_address') }}</p>
          <label v-for="a in addresses ?? []" :key="a.id" class="opf-check" data-testid="gorder-address">
            <input v-model="addressId" type="radio" name="gof-address" :value="a.id" /><span>{{ line(a) }}<small>{{ [a.contact_name, a.place_address].filter(Boolean).join(' · ') }}</small></span></label>
        </template>
        <span class="opf-l">{{ t('ug.go.minutes') }}</span>
        <div class="opf-hours" role="radiogroup" :aria-label="t('ug.go.minutes')">
          <button v-for="m in GORDER_MINUTES" :key="m" type="button" role="radio" :aria-checked="minutes === m" :class="{ on: minutes === m }" data-testid="gorder-minutes" :data-m="m" @click="minutes = m">{{ t('ug.go.m' + m) }}</button>
        </div>
        <label class="opf-l" for="gof-note">{{ t('ug.go.note') }}</label>
        <input id="gof-note" v-model="note" type="text" :maxlength="GORDER_NOTE_MAX" :placeholder="t('ug.go.note_ph')" data-testid="gorder-note" />
        <span class="opf-l">{{ t('ug.go.who_pays') }}</span>
        <label class="opf-check" data-testid="gorder-pay" data-pay="split"><input v-model="treat" type="radio" name="gof-pay" :value="false" /><span>{{ t('ug.go.pay_split') }}</span></label>
        <label class="opf-check" data-testid="gorder-pay" data-pay="treat"><input v-model="treat" type="radio" name="gof-pay" :value="true" /><span>{{ t('ug.go.pay_treat') }}</span></label>
        <template v-if="treat">
          <label class="opf-l" for="gof-cap">{{ t('ug.go.cap') }}</label>
          <input id="gof-cap" v-model="capText" type="text" inputmode="decimal" maxlength="9" data-testid="gorder-cap" />
          <p class="small muted">{{ t('ug.go.cap_hint') }}</p>
          <p class="small muted">{{ t('ug.go.treat_hint') }}</p>
        </template>
        <p v-else class="small muted">{{ t('ug.go.pay_hint') }}</p>
        <p v-if="wrong || error" class="banner bad" data-testid="gorder-error">{{ wrong || error }}</p>
        <RouterLink v-for="m in wrong ? [] : mine ?? []" :key="m.id" class="btn small" :to="`/group-orders/${m.id}`" data-testid="gorder-mine">{{ m.store ? t('ug.go.see_mine', { store: m.store }) : t('ug.go.see_mine_one') }}</RouterLink>
      </div>
      <div class="opf-foot">
        <button class="btn primary" :disabled="busy" data-testid="gorder-send">{{ t(fixed ? 'ug.go.start_link' : 'ug.go.send') }}</button>
      </div>
    </form>
  </div>
</template>
