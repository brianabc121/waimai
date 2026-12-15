<script setup lang="ts">
// 换分店 on an outlet's page (docs/CHAIN_DESIGN.md §8.3, §24.13, 效果图 09):
// the brand's other outlets near the customer; picking one shows the cart as
// that outlet has it — each line at its price there, the lines it cannot
// take struck out — and the goods before and after. Switching writes the
// cart into that outlet's cart (where to deliver, how, and the notes come
// along) and opens its page. Delivery and offers are worked out at its
// checkout as for any cart there.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get } from '../api'
import { cart, lineKey, linePrice, useCart, type CartLine } from '../cart'
import { locale, money, mn, pick, t } from '../i18n'
import { distanceText, mall, mallSpot } from '../mall'
import { fromCart } from '../extras'
import { carryCart, mallBrand, type BrandOutlet, type CarriedLine, type ChainRef } from '../mallBrand'
import { latest } from '../retry'
import { storePath } from '../site'
import type { Item, Storefront } from '../types'

const props = defineProps<{ chain: ChainRef; slug: string; items: Map<number, Item>; currency: string }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()
const outlets = ref<BrandOutlet[]>([])
const loading = ref(true), error = ref(''), busy = ref(false)
const to = ref('')
const there = ref<Map<number, Item> | null>(null)
const carried = ref<CarriedLine[]>([])

const spot = computed(() => mall.loc?.source === 'region' ? null : mallSpot())
onMounted(async () => {
  try {
    const p = await mallBrand(props.chain.slug, spot.value)
    outlets.value = p.outlets
  } catch { error.value = t('offline') }
  loading.value = false
})
const others = computed(() => outlets.value.filter(o => o.slug !== props.slug))
const here = computed(() => outlets.value.find(o => o.slug === props.slug) ?? null)
const outletName = (o: BrandOutlet) => o.store || o.name_tr || pick(o.name, o.name_en)
const target = computed(() => outlets.value.find(o => o.slug === to.value) ?? null)

// an outlet picked since: what comes back for the one before, done or
// failed, is dropped (review 5b80f72 F04-16)
const turn = latest()
async function choose(slug: string) {
  const mine = turn.next()
  to.value = slug; there.value = null; carried.value = []; error.value = ''
  if (!cart.lines.length) { busy.value = false; return }
  busy.value = true
  try {
    const [c, sf] = await Promise.all([carryCart(props.chain.slug, props.slug, slug, cart.lines),
      get<Storefront>(`/stores/${encodeURIComponent(slug)}?lang=${locale.value}`)])
    if (!mine()) return
    carried.value = c.lines
    there.value = new Map(sf.categories.flatMap(x => x.items).map(i => [i.id, i]))
  } catch { if (mine()) error.value = t('offline') } finally { if (mine()) busy.value = false }
}

// each line as it is here and as it would be there
const rows = computed(() => cart.lines.map((l, i) => {
  const c = carried.value[i]
  const now = linePrice(l, props.items)
  const it = props.items.get(l.item_id)
  const next = c && !c.missing && there.value ? linePrice({ ...l, item_id: c.item_id, option_ids: c.option_ids }, there.value) : null
  // the choices, as the cart shows them
  const x = fromCart(it, l.option_ids)
  const choices = [...x.specs, ...x.adds.flatMap(a => a.items.map(i => i.name))].join(' · ')
  return { key: l.key, name: it ? mn(it) : '', choices, qty: l.qty, now, next, missing: c?.missing ?? (there.value && next == null ? 'item' : '') }
}))
const before = computed(() => rows.value.reduce((s, r) => s + (r.now ?? 0) * r.qty, 0))
const after = computed(() => rows.value.reduce((s, r) => s + (r.missing ? 0 : (r.next ?? 0) * r.qty), 0))
const ready = computed(() => !!target.value && !busy.value && (!cart.lines.length || (!!there.value && carried.value.length === cart.lines.length)))

function go() {
  const o = target.value
  if (!o || !ready.value) return
  // what goes along: where and how, the notes, and the lines the outlet takes
  const keep = { service: cart.service, lat: cart.lat, lng: cart.lng, placeLabel: cart.placeLabel, addressId: cart.addressId, name: cart.name,
    addressLine: cart.addressLine, addressUnit: cart.addressUnit, addressNote: cart.addressNote, note: cart.note }
  const lines: CartLine[] = []
  cart.lines.forEach((l, i) => {
    const c = carried.value[i]
    if (!c || c.missing) return
    lines.push({ ...l, item_id: c.item_id, option_ids: [...c.option_ids].sort((a, b) => a - b), note_tags: [...c.note_tags] })
  })
  useCart(o.slug)
  Object.assign(cart, keep, { zoneId: null, noteTags: [], basket: 1 })
  cart.lines = []
  for (const l of lines) {
    const key = lineKey(l.basket, l.item_id, l.option_ids, l.note, l.note_tags)
    const same = cart.lines.find(x => x.key === key)
    if (same) same.qty = Math.min(99, same.qty + l.qty)
    else cart.lines.push({ ...l, key })
  }
  if (o.no_delivery && o.pickup) cart.service = 'pickup'
  emit('close')
  void router.push(storePath(o.slug))
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet os" data-testid="outlet-switch">
      <div class="os-head">
        <h2 class="grow">{{ t('ls.os.title') }}</h2>
        <button class="x" :aria-label="t('close')" @click="emit('close')">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
      </div>
      <div class="os-body">
        <p v-if="loading" class="muted">{{ t('loading') }}</p>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div v-if="here" class="os-o now"><span class="row1"><b>{{ outletName(here) }} {{ t('ls.os.now') }}</b>
          <span v-if="here.distance_m != null" class="km">{{ distanceText(here.distance_m) }}</span></span></div>
        <p v-if="!loading && !others.length" class="muted">{{ t('ls.os.none') }}</p>
        <button v-for="o in others" :key="o.slug" type="button" class="os-o" :class="{ on: o.slug === to }" data-testid="outlet-option" :data-slug="o.slug"
          @click="choose(o.slug)">
          <span class="row1"><b>{{ outletName(o) }}</b><span v-if="o.distance_m != null" class="km">{{ distanceText(o.distance_m) }}</span></span>
          <span class="row2">
            <template v-if="o.status !== 'open'">{{ o.status === 'paused' ? t('ml.paused') : t('ml.closed') }}</template>
            <template v-else-if="o.no_delivery">{{ o.pickup ? t('ls.bp.too_far_pickup') : t('ls.bp.too_far') }}</template>
            <template v-else-if="o.delivery">{{ o.delivery.fee ? `${t('ml.fee_word')} ${money(o.delivery.fee, o.currency)}` : t('ml.fee_free') }}
              <template v-if="o.delivery.eta_minutes"> · {{ t('ml.minutes', { n: o.delivery.eta_minutes }) }}</template></template>
          </span>
        </button>

        <section v-if="target" class="os-cart" data-testid="outlet-cart">
          <p v-if="!cart.lines.length" class="muted">{{ t('ls.os.empty') }}</p>
          <template v-else>
            <b>{{ t('ls.os.recount', { name: outletName(target) }) }}</b>
            <p v-if="busy" class="muted">{{ t('loading') }}</p>
            <div v-for="r in rows" :key="r.key" class="os-l" :class="{ gone: r.missing }" data-testid="outlet-line" :data-missing="r.missing || undefined">
              <span class="grow"><span class="nm">{{ r.name }} ×{{ r.qty }}</span>
                <small v-if="r.choices" class="muted">{{ r.choices }}</small>
                <small v-if="r.missing" class="why">{{ t(r.missing === 'option' ? 'ls.os.gone_option' : 'ls.os.gone_item', { name: outletName(target) }) }}</small>
                <small v-else-if="r.next === r.now" class="muted">{{ t('ls.os.same') }}</small></span>
              <s v-if="r.missing && r.now != null">{{ money(r.now * r.qty, currency) }}</s>
              <span v-else-if="r.next != null" data-testid="outlet-line-price"><s v-if="r.now != null && r.now !== r.next" class="muted">{{ money(r.now * r.qty, currency) }}</s>{{ ' ' }}
                <b>{{ money(r.next * r.qty, target.currency) }}</b></span>
            </div>
            <div v-if="there" class="os-l sum"><span class="grow"><b>{{ t('ls.os.goods') }}</b><small class="muted">{{ t('ls.os.later') }}</small></span>
              <span data-testid="outlet-goods"><s v-if="before !== after" class="muted">{{ money(before, currency) }}</s> <b>{{ money(after, target.currency) }}</b></span></div>
          </template>
        </section>
      </div>
      <div class="os-f">
        <button class="btn primary block" :disabled="!ready" data-testid="outlet-go" @click="go">{{ target ? t('ls.os.go', { name: outletName(target) }) : t('ls.os.switch') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sheet.os { display: flex; flex-direction: column; max-height: 88vh; }
.os-head { display: flex; align-items: center; gap: 12px; padding: 16px 16px 12px; }
.os-head h2 { margin: 0; font-size: 18px; color: #2f1810; }
.os-head .x { flex: none; width: 36px; height: 36px; border: 0; border-radius: 50%; background: #f3eee7; color: var(--muted); display: grid; place-items: center; cursor: pointer; padding: 0; }
.os-body { flex: 1; overflow: auto; padding: 4px 16px 12px; display: flex; flex-direction: column; gap: 10px; }
.os-o { display: flex; flex-direction: column; gap: 4px; width: 100%; text-align: start; background: #fff; border: 1px solid var(--line); border-radius: 14px; padding: 12px 14px; font: inherit; color: var(--ink); cursor: pointer; }
.os-o.now { cursor: default; background: #faf6f0; }
.os-o.on { border-color: var(--red, #a02c20); box-shadow: 0 0 0 1.5px var(--red, #a02c20) inset; }
.os-o .row1 { display: flex; justify-content: space-between; gap: 8px; }
.os-o .km { color: var(--red, #a02c20); font-weight: 700; white-space: nowrap; }
.os-o .row2 { font-size: 13px; color: var(--muted); }
.os-cart { background: #fffaf2; border: 1px solid #efe2cf; border-radius: 14px; padding: 12px 14px; display: flex; flex-direction: column; gap: 2px; }
.os-l { display: flex; align-items: center; gap: 10px; padding: 8px 0; border-top: 1px solid #f1e7d8; }
.os-l .grow { display: flex; flex-direction: column; min-width: 0; }
.os-l .nm { overflow-wrap: anywhere; }
.os-l.gone .nm, .os-l .why { color: var(--red, #a02c20); }
.os-l s { color: var(--muted); }
.os-l.sum { border-top: 1px dashed #e2d3bd; }
.os-f { padding: 12px 16px calc(12px + env(safe-area-inset-bottom)); border-top: 1px solid var(--line); }
.grow { flex: 1; min-width: 0; }
</style>
