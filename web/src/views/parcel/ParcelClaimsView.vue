<script setup lang="ts">
// 理赔 (docs/PARCEL_DESIGN.md §5.7): the claims customers asked for, open
// first. Each shows what it is for, the photos and the amount suggested by
// the line's rules (JY12). The store pays it into the customer's balance
// here (journal claim_credit) or outside the app (only written down, a
// payout photo kept), or refuses it with a reason; a payment into the
// balance can later be given as cash instead (journal claim_revoke). Every
// button that moves money sends an Idempotency-Key.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, newKey, post, upload } from '../../api'
import { money, t, whenText } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { shrink } from '../../photo'
import { parcelBase, parcelPhoto, type ParcelClaim } from '../../parcel'

const route = useRoute(), router = useRouter()
const VIEWS = ['open', 'paid', 'refused', 'all'] as const
const view = ref<string>(VIEWS.includes(route.query.view as never) ? String(route.query.view) : route.query.c ? 'all' : 'open')
const list = ref<ParcelClaim[]>([]), error = ref(''), notice = ref(''), busy = ref(false)
const picked = ref<number>(Number(route.query.c) || 0)
const cur = computed(() => list.value.find(c => c.id === picked.value) ?? null)
const m = (v: number, c = cur.value?.currency) => money(v, c ?? 'PHP')
const cents = (s: string) => Math.round(Number(s || 0) * 100)

async function load() {
  try { list.value = (await get<{ claims: ParcelClaim[] }>(`${parcelBase()}/claims?status=${view.value}`)).claims; error.value = '' }
  catch (e) { error.value = (e as Error).message }
}
onMounted(load)
watch(view, v => { void router.replace({ query: { ...route.query, view: v } }); void load() })
watch(picked, id => { void router.replace({ query: { ...route.query, c: id || undefined } }); reset() })

// ---- deciding ----
const dc = ref({ pay: true, amount: '', method: 'balance', way: 'cash', reason: '' })
const rv = ref({ amount: '', way: 'cash' })
let decideKey = '', revokeKey = ''
function reset() {
  const c = cur.value
  dc.value = { pay: true, amount: c ? String(c.suggested / 100) : '', method: c?.can_balance ? 'balance' : 'offline', way: 'cash', reason: '' }
  rv.value = { amount: '', way: 'cash' }
  decideKey = newKey(); revokeKey = newKey(); notice.value = ''
}
watch(cur, (n, o) => { if (n?.id !== o?.id) reset() })
const needReason = computed(() => !!cur.value && (!dc.value.pay || cents(dc.value.amount) !== cur.value.suggested))
const canDecide = computed(() => !busy.value && (!needReason.value || !!dc.value.reason.trim()) && (!dc.value.pay || cents(dc.value.amount) > 0))
function replace(c: ParcelClaim) { const i = list.value.findIndex(x => x.id === c.id); if (i >= 0) list.value[i] = c }
async function decide() {
  const c = cur.value
  if (!c || !canDecide.value) return
  busy.value = true; error.value = ''
  try {
    const x = dc.value
    replace(await post<ParcelClaim>(`${parcelBase()}/claims/${c.id}/decide`, {
      pay: x.pay, amount: x.pay ? cents(x.amount) : 0, method: x.pay ? x.method : '', offline_way: x.pay && x.method === 'offline' ? x.way : '', reason: x.reason.trim(),
    }, { 'Idempotency-Key': decideKey }))
    decideKey = newKey()
    notice.value = t('jy.cl.m.done')
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const left = computed(() => cur.value ? cur.value.amount - cur.value.revoked : 0)
async function revoke() {
  const c = cur.value
  if (!c || cents(rv.value.amount) <= 0) return
  busy.value = true; error.value = ''
  try {
    replace(await post<ParcelClaim>(`${parcelBase()}/claims/${c.id}/revoke`, { amount: cents(rv.value.amount), way: rv.value.way }, { 'Idempotency-Key': revokeKey }))
    revokeKey = newKey(); rv.value.amount = ''
    notice.value = t('jy.cl.m.done')
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}

// ---- photos: what came broken, or the payout outside the app ----
const photoKind = ref('damage'), photoIn = ref<HTMLInputElement>()
function addPhoto(kind: string) { photoKind.value = kind; photoIn.value?.click() }
async function sendPhoto(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  const c = cur.value
  if (!file || !c) return
  busy.value = true; error.value = ''
  try { await upload(`${parcelBase()}/claims/${c.id}/photos?kind=${photoKind.value}`, await shrink(file)); await load() } catch (err) { error.value = (err as Error).message }
  busy.value = false
}

function calcText(c: ParcelClaim): string {
  const k = c.suggest_calc
  if (k.insured) return t('jy.cl.calc_insured', { cny: k.declared_cny / 100, declared: m(k.declared, c.currency) })
  return t(k.declared > 0 ? 'jy.cl.calc_times' : 'jy.cl.calc_times_nocap', { freight: m(k.freight, c.currency), times: k.times, declared: m(k.declared, c.currency) })
}
const tone = (s: string) => s === 'open' ? 'warn' : s === 'paid' ? 'ok' : 'bad'
</script>

<template>
  <div class="page ox-page" data-testid="parcel-claims">
    <div class="ox-head">
      <div><h1>{{ t('jy.n.claims') }}</h1><p class="ox-sub">{{ t('jy.cl.m.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad" data-testid="claims-error">{{ error }}</div>
    <div class="ox-tools">
      <div class="ox-chips"><button v-for="v in VIEWS" :key="v" :class="{ on: view === v }" :data-view="v" @click="view = v">{{ t('jy.cl.m.v.' + v) }}</button></div>
    </div>
    <div class="ox-split" :class="{ one: !cur }">
      <div class="ox-panel flush ox-scroll">
        <table class="data">
          <thead><tr><th>{{ t('jy.o.col.no') }}</th><th>{{ t('jy.cl.m.who') }}</th><th>{{ t('jy.cl.title') }}</th><th>{{ t('jy.o.col.state') }}</th><th class="right">{{ t('jy.cl.m.amount') }}</th></tr></thead>
          <tbody>
            <tr v-for="c in list" :key="c.id" class="click" :class="{ on: picked === c.id }" data-testid="claim-row" :data-no="c.public_no" @click="picked = c.id">
              <td><b>{{ c.public_no }}</b><div class="muted small">{{ whenText(c.created_at) }}</div></td>
              <td>{{ c.mark }}<div class="muted small">{{ c.customer_name }}</div></td>
              <td>{{ t('jy.cl.k.' + c.kind) }}<div v-if="c.parcel_ids.length" class="muted small">{{ t('jy.parcels_n', { n: c.parcel_ids.length }) }}</div></td>
              <td><span class="ox-pill" :class="tone(c.status)">{{ t('jy.cl.s.' + c.status) }}</span></td>
              <td class="right">{{ c.status === 'paid' ? m(c.amount, c.currency) : m(c.suggested, c.currency) }}</td>
            </tr>
            <tr v-if="!list.length"><td colspan="5" class="ox-empty" data-testid="claims-empty">{{ t('jy.cl.m.none') }}</td></tr>
          </tbody>
        </table>
      </div>

      <aside v-if="cur" class="ox-panel panel" data-testid="claim-panel" :data-status="cur.status">
        <div class="row between">
          <h2 class="no">{{ cur.public_no }} <span class="ox-pill" :class="tone(cur.status)">{{ t('jy.cl.s.' + cur.status) }}</span></h2>
          <button class="btn link" :aria-label="t('close')" @click="picked = 0">×</button>
        </div>
        <div class="small"><b>{{ cur.mark }}</b> {{ cur.customer_name }} · {{ shopPhone(cur.customer_phone) }}</div>
        <router-link class="small" :to="{ path: '/merchant/parcel/orders', query: { o: cur.order_id } }">{{ t('jy.cl.m.order', { no: cur.public_no }) }} ›</router-link>
        <div v-if="notice" class="banner ok">{{ notice }}</div>
        <h3>{{ t('jy.cl.k.' + cur.kind) }}</h3>
        <div v-if="cur.note" class="small">“{{ cur.note }}”</div>
        <div v-if="cur.asked" class="small muted">{{ t('jy.cl.asked_was', { amount: m(cur.asked) }) }}</div>
        <div class="small"><b data-testid="claim-suggested">{{ t('jy.cl.suggested', { amount: m(cur.suggested) }) }}</b></div>
        <div class="small muted">{{ calcText(cur) }}</div>
        <div v-if="cur.photos.length" class="phs">
          <a v-for="ph in cur.photos" :key="ph.id" :href="parcelPhoto(ph.id, true)" target="_blank" rel="noopener" :title="ph.kind"><img :src="parcelPhoto(ph.id)" alt="" loading="lazy" /></a>
        </div>

        <!-- open: pay or refuse -->
        <section v-if="cur.status === 'open'" class="sub" data-testid="claim-decide">
          <h3>{{ t('jy.cl.m.decide') }}</h3>
          <div class="row wrap">
            <label class="check"><input v-model="dc.pay" type="radio" :value="true" data-testid="dc-pay" />{{ t('jy.cl.m.pay') }}</label>
            <label class="check"><input v-model="dc.pay" type="radio" :value="false" data-testid="dc-refuse" />{{ t('jy.cl.m.refuse') }}</label>
          </div>
          <template v-if="dc.pay">
            <label class="field"><span>{{ t('jy.cl.m.amount') }}</span><input v-model="dc.amount" type="number" min="0.01" step="0.01" inputmode="decimal" data-testid="dc-amount" /></label>
            <span class="muted small">{{ t('jy.cl.m.method') }}</span>
            <label class="check" :class="{ off: !cur.can_balance }"><input v-model="dc.method" type="radio" value="balance" :disabled="!cur.can_balance" data-testid="dc-balance" />{{ t('jy.cl.m.to_balance') }}</label>
            <div v-if="!cur.can_balance" class="small muted">{{ t('jy.cl.m.no_account') }}</div>
            <div class="row wrap">
              <label class="check"><input v-model="dc.method" type="radio" value="offline" data-testid="dc-offline" />{{ t('jy.cl.m.offline') }}</label>
              <select v-if="dc.method === 'offline'" v-model="dc.way" data-testid="dc-way"><option v-for="w in ['cash', 'transfer', 'other']" :key="w" :value="w">{{ t('jy.cl.way.' + w) }}</option></select>
            </div>
          </template>
          <label class="field"><span>{{ t('jy.cl.m.reason') }}</span><input v-model="dc.reason" maxlength="300" data-testid="dc-reason" /></label>
          <div v-if="needReason && !dc.reason.trim()" class="small muted">{{ t('jy.cl.m.reason_need') }}</div>
          <div class="row wrap">
            <button class="btn primary" :disabled="!canDecide" data-testid="dc-go" @click="decide">{{ dc.pay ? t('jy.cl.m.pay') + ' ' + m(cents(dc.amount)) : t('jy.cl.m.refuse') }}</button>
            <button class="btn small" :disabled="busy" @click="addPhoto('damage')">{{ t('jy.cl.m.damage_photo') }}</button>
          </div>
        </section>

        <!-- paid -->
        <template v-else-if="cur.status === 'paid'">
          <div class="small" data-testid="claim-paid">
            {{ cur.method === 'balance' ? t('jy.cl.m.to_balance') : t('jy.cl.m.offline') + ' · ' + t('jy.cl.way.' + (cur.offline_way || 'other')) }} · <b>{{ m(cur.amount) }}</b>
            <template v-if="cur.revoked"> · {{ t('jy.cl.revoked', { amount: m(cur.revoked) }) }}</template>
          </div>
          <div v-if="cur.reason" class="small muted">{{ t('jy.cl.reason', { text: cur.reason }) }}</div>
          <button v-if="cur.method === 'offline'" class="btn small" :disabled="busy" data-testid="claim-payout-photo" @click="addPhoto('payout')">{{ t('jy.cl.m.payout_photo') }}</button>
          <section v-if="cur.method === 'balance' && left > 0" class="sub" data-testid="claim-revoke">
            <h3>{{ t('jy.cl.m.revoke') }}</h3>
            <p class="small muted">{{ t('jy.cl.m.revoke_sub', { amount: m(left) }) }}</p>
            <div class="row wrap">
              <input v-model="rv.amount" type="number" min="0.01" step="0.01" inputmode="decimal" :placeholder="t('jy.cl.m.amount')" data-testid="rv-amount" />
              <select v-model="rv.way"><option v-for="w in ['cash', 'transfer', 'other']" :key="w" :value="w">{{ t('jy.cl.way.' + w) }}</option></select>
              <button class="btn small" :disabled="busy || cents(rv.amount) <= 0 || cents(rv.amount) > left" data-testid="rv-go" @click="revoke">{{ t('jy.cl.m.revoke_go') }}</button>
            </div>
          </section>
        </template>
        <div v-else-if="cur.reason" class="small muted">{{ t('jy.cl.reason', { text: cur.reason }) }}</div>
        <div v-if="cur.decided_at" class="small muted">{{ t('jy.cl.m.done') }} · {{ whenText(cur.decided_at) }}</div>
        <input ref="photoIn" type="file" accept="image/*" hidden @change="sendPhoto" />
      </aside>
    </div>
  </div>
</template>

<style scoped>
.panel { display: grid; gap: 6px; align-content: start; }
.no { margin: 0; font-size: 18px; display: flex; gap: 8px; align-items: center; }
h3 { font-size: 15px; margin: 12px 0 4px; }
.sub { border-top: 1px dashed var(--line); padding-top: 4px; display: grid; gap: 6px; }
.phs { display: flex; gap: 6px; flex-wrap: wrap; }
.phs img { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); }
.check.off { opacity: .55; }
.ox-split.one { grid-template-columns: 1fr; }
</style>
