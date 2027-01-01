<script setup lang="ts">
// 市场营销 → 次卡 / 课包 (docs/BOOKING_DESIGN.md §11, docs/SERVICE_DESIGN.md
// §5.12): the cards the store sells, the cards its guests bought, what each
// card paid for, and giving one back. Selling one is at the counter
// (点单 → 会员充值 → 买次卡).
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, newKey } from '../../api'
import { latest } from '../../retry'
import { currencySymbol, money, pick, t, toMajor, toMinor, whenText } from '../../i18n'
import { can, session } from '../../session'
import { featureOn } from '../../features'
import '../../officeStrings'
import ApproveDialog from '../ApproveDialog.vue'
import { useDesk } from '../service/desk'
import { dayOf } from '../staff/time'
import {
  branchPacks, cancelPackSale, packErr, packPlans, packRefundQuote, pct, refundPack, savePackPlan, usesText,
  type CustomerPack, type PackPlan, type PackRefundQuote, type PacksInfo,
} from '../../packs'

const bid = session.branchId!
const desk = useDesk()
const plans = ref<PackPlan[]>([]), info = ref<PacksInfo | null>(null)
const cards = ref<CustomerPack[]>([])
const error = ref(''), notice = ref('')
const cur = computed(() => info.value?.currency ?? 'PHP')
const tz = computed(() => info.value?.timezone || 'UTC')
const m = (v: number) => money(v, cur.value)
const phone = ref('')

async function loadCards() {
  try { cards.value = await branchPacks(bid, phone.value.trim()) } catch (e) { error.value = packErr(e) }
}
async function load() {
  error.value = ''
  try {
    const r = await packPlans(bid)
    plans.value = r.items; info.value = r.info
  } catch (e) { error.value = packErr(e) }
  await loadCards()
}
onMounted(() => { void load(); void desk.load() })

// ---- the cards on sale ----
const perUse = (p: { price: number; uses: number }) => Math.round(p.price / Math.max(1, p.uses))
const savePct = (p: PackPlan) => p.unit_value > perUse(p) ? Math.round((p.unit_value - perUse(p)) * 10000 / p.unit_value) : 0
interface PlanForm { id: number; name: string; name_en: string; item_ids: number[]; uses: number; price: string; unit_value: string; valid_days: string; on: boolean; sort: number }
const editing = ref<PlanForm | null>(null), saving = ref(false), formErr = ref('')
function edit(p?: PackPlan) {
  formErr.value = ''
  editing.value = p
    ? { id: p.id, name: p.name, name_en: p.name_en, item_ids: [...p.item_ids], uses: p.uses, price: String(toMajor(p.price)), unit_value: String(toMajor(p.unit_value)),
      valid_days: p.valid_days ? String(p.valid_days) : '', on: p.status === 'on', sort: p.sort }
    : { id: 0, name: '', name_en: '', item_ids: [], uses: 10, price: '', unit_value: '', valid_days: '365', on: true, sort: 0 }
}
// the value of one use shown on the card: the first service's price unless typed
const firstPrice = computed(() => {
  const id = editing.value?.item_ids[0]
  return id ? desk.itemById.value.get(id)?.price ?? 0 : 0
})
async function savePlan() {
  const f = editing.value
  if (!f) return
  saving.value = true; formErr.value = ''
  try {
    await savePackPlan(bid, f.id, {
      name: f.name.trim(), name_en: f.name_en.trim(), item_ids: f.item_ids, uses: f.uses, price: toMinor(f.price),
      unit_value: f.unit_value.trim() ? toMinor(f.unit_value) : firstPrice.value, valid_days: f.valid_days.trim() ? Math.round(Number(f.valid_days)) : null,
      status: f.on ? 'on' : 'off', sort: f.sort,
    })
    editing.value = null; notice.value = t('pk.saved'); await load()
  } catch (e) { formErr.value = packErr(e) } finally { saving.value = false }
}

// ---- the cards sold ----
const open = ref<number | null>(null)
const statusOf = (c: CustomerPack) => c.status === 'active' && c.expired ? 'expired' : c.status
const tone: Record<string, string> = { pending: 'gold', active: 'ok', used_up: 'off', refunded: 'off', cancelled: 'off', expired: 'off' }
async function cancel(c: CustomerPack) {
  error.value = ''
  try { await cancelPackSale(bid, c.id); await loadCards() } catch (e) { error.value = packErr(e) }
}

// ---- giving one back (BK7 for cards): a manager or the owner approves ----
const back = reactive({ card: null as CustomerPack | null, reason: 'customer', quote: null as PackRefundQuote | null, payType: 'cash', note: '', busy: false, err: '' })
const approving = ref(false)
let idem = ''
// The amount on the button is the one for the reason chosen: an answer for
// another card or reason is dropped, the amount goes while a new one is
// asked for, and the amount shown is sent along for the server to hold the
// refund to (review 5b80f72 F03-4: change the reason and confirm at once,
// and the screen said the old reason's amount while the new one's was paid).
const quoting = latest()
async function quote() {
  const card = back.card
  if (!card) return
  const mine = quoting.next()
  back.err = ''; back.quote = null
  try {
    const q = await packRefundQuote(bid, card.id, back.reason)
    if (mine()) back.quote = q
  } catch (e) { if (mine()) back.err = packErr(e) }
}
function startBack(c: CustomerPack) {
  Object.assign(back, { card: c, reason: 'customer', quote: null, payType: 'cash', note: '', busy: false, err: '' })
  idem = newKey(); void quote()
}
function setReason(r: string) {
  if (back.busy || r === back.reason) return
  back.reason = r; idem = newKey(); void quote()
}
async function giveBack(headers?: Record<string, string>) {
  const card = back.card, shown = back.quote
  if (!card || !shown || shown.reason !== back.reason) return
  if (!headers && !confirm(t('pk.r.ask'))) return
  back.busy = true; back.err = ''
  try {
    const q = await refundPack(bid, card.id, { reason: shown.reason, pay_type: back.payType, method: '', note: back.note.trim(), expect: shown.paid },
      { ...headers, 'Idempotency-Key': idem })
    notice.value = t('pk.r.done', { amt: m(q.paid) }); back.card = null; await load()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'STORED_NEEDS_APPROVAL') approving.value = true
    else {
      // the card was used meanwhile: show what it pays back now, and say so
      if (e instanceof ApiError && e.code === 'PACK_QUOTE_CHANGED') { idem = newKey(); await quote() }
      back.err = packErr(e)
    }
  } finally { back.busy = false }
}
const payTypes = ['cash', 'transfer', 'online', 'other']
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="packs-page">
    <div class="ox-head">
      <div><h1>{{ t('pk.title') }}</h1><p class="ox-sub">{{ t('pk.sub') }}</p></div>
      <div class="ox-acts">
        <router-link v-if="can('stored.topup')" class="btn" to="/merchant/order/topup?tab=pack">{{ t('pk.d.tab_pack') }} ›</router-link>
        <button data-help="pk-new" v-if="info?.enabled && can('promo') && featureOn('packs')" class="btn primary" data-testid="pk-new" @click="edit()">＋ {{ t('pk.new') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="pk-error" @click="error = ''">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="pk-notice" @click="notice = ''">{{ notice }}</div>
    <div v-if="info && !info.enabled" class="banner warn" data-testid="pk-off">{{ t('pk.off') }}</div>

    <div v-if="info" class="ox-stats">
      <div class="ox-stat"><span class="l">{{ t('pk.owed') }}</span><b class="v" data-testid="pk-owed">{{ m(info.principal) }}</b>
        <small class="s">{{ t('pk.a.cap_hint') }}: {{ m(info.cap) }}</small></div>
      <div class="ox-stat"><span class="l">{{ t('pk.plans') }}</span><b class="v">{{ plans.filter(p => p.status === 'on').length }}</b>
        <small class="s">{{ t('pk.sold', { n: plans.reduce((s, p) => s + p.sold, 0), amt: m(plans.reduce((s, p) => s + p.principal, 0)) }) }}</small></div>
    </div>

    <section class="ox-panel">
      <div class="ox-panel-h"><h2>{{ t('pk.plans') }}</h2></div>
      <div v-if="!plans.length" class="ox-empty">{{ t('pk.none') }}</div>
      <div class="plans">
        <div v-for="p in plans" :key="p.id" class="plan" :class="{ off: p.status !== 'on' }" data-testid="pk-plan">
          <div class="row between"><b class="nm">{{ pick(p.name, p.name_en) }}</b>
            <span class="tag" :class="p.status === 'on' ? 'ok' : 'off'">{{ t('pk.st.' + p.status) }}</span></div>
          <div class="price" data-testid="pk-plan-price">{{ t('pk.price_uses', { n: p.uses }) }} <b>{{ m(p.price) }}</b></div>
          <div class="small">{{ t('pk.per_use', { amt: m(perUse(p)) }) }}<template v-if="savePct(p)"> · <b class="save">{{ t('pk.save_pct', { pct: pct(savePct(p)) }) }}</b></template></div>
          <div class="small muted">{{ p.item_names.join(' / ') }}</div>
          <div class="small muted">{{ p.valid_days ? t('pk.days', { n: p.valid_days }) : t('pk.never') }} · {{ t('pk.sold', { n: p.sold, amt: m(p.principal) }) }}</div>
          <button v-if="can('promo') && featureOn('packs')" class="btn small" data-testid="pk-edit" @click="edit(p)">{{ t('pk.edit') }}</button>
        </div>
      </div>
    </section>

    <section class="ox-panel">
      <div class="ox-panel-h"><h2 class="grow">{{ t('pk.cards') }}</h2>
        <form class="row" @submit.prevent="loadCards">
          <input v-model="phone" inputmode="tel" :placeholder="t('pk.search')" data-testid="pk-phone" />
          <button class="btn small">{{ t('pk.find') }}</button></form></div>
      <div v-if="!cards.length" class="ox-empty">—</div>
      <table v-else class="data">
        <thead><tr><th>{{ t('pk.c.time') }}</th><th>{{ t('pk.c.customer') }}</th><th>{{ t('pk.c.card') }}</th><th>{{ t('pk.c.left') }}</th>
          <th class="num">{{ t('pk.c.principal') }}</th><th>{{ t('pk.c.status') }}</th><th>{{ t('pk.c.by') }}</th><th></th></tr></thead>
        <tbody>
          <template v-for="c in cards" :key="c.id">
            <tr data-testid="pk-card" :data-status="statusOf(c)" :data-phone="c.phone">
              <td class="small">{{ whenText(c.paid_at ?? c.created_at, tz) }}</td><td>{{ c.phone }}</td>
              <td>{{ pick(c.name, c.name_en) }}<div v-if="c.expires_at" class="small muted">{{ t('pk.expires', { day: dayOf(c.expires_at, tz) }) }}</div></td>
              <td data-testid="pk-left">{{ usesText(c) }}</td><td class="num ox-money">{{ m(c.principal_left) }}</td>
              <td><span class="tag" :class="tone[statusOf(c)]">{{ t('pk.cs.' + statusOf(c)) }}</span>
                <div v-if="c.status === 'refunded'" class="small muted">{{ t('pk.r.done', { amt: m(c.refund_paid) }) }}</div></td>
              <td class="small">{{ c.sold_by }}</td>
              <td class="acts">
                <button class="btn small link" data-testid="pk-log" @click="open = open === c.id ? null : c.id">{{ t('pk.log') }}</button>
                <button v-if="c.status === 'active' && can('stored.topup', 'stored.cashout')" class="btn small" data-testid="pk-back" @click="startBack(c)">{{ t('pk.r.btn') }}</button>
                <button v-if="c.status === 'pending' && can('stored.topup')" class="btn small link" @click="cancel(c)">{{ t('pk.f.cancel') }}</button>
              </td>
            </tr>
            <tr v-if="open === c.id" class="log"><td colspan="8">
              <div v-if="!c.use_log.length" class="small muted">{{ t('pk.log_none') }}</div>
              <div v-for="u in c.use_log" :key="u.id" class="small" :class="{ gone: u.returned_at }" data-testid="pk-use">
                {{ whenText(u.at, tz) }} · {{ u.public_no }} · {{ t('pk.log_line', { service: u.service, value: m(u.value), p: m(u.principal), d: m(u.discount) }) }}
                <template v-if="u.staff"> · {{ u.staff }}</template><span v-if="u.returned_at" class="tag off">{{ t('pk.log_back') }}</span></div>
            </td></tr>
          </template>
        </tbody>
      </table>
    </section>
  </div>

  <div v-if="editing" class="ce-mask" @click.self="editing = null">
    <form class="ce" data-testid="pk-editor" @submit.prevent="savePlan">
      <div class="ce-h"><h2>{{ editing.id ? t('pk.edit') : t('pk.new') }}</h2><button type="button" class="x" @click="editing = null">✕</button></div>
      <div class="ce-b">
        <label class="field"><span>{{ t('pk.f.name') }}</span><input v-model="editing.name" maxlength="60" required :placeholder="t('pk.f.name_ph')" data-testid="pk-name" /></label>
        <div class="field"><span>{{ t('pk.f.items') }}</span>
          <div class="items"><label v-for="x in desk.services.value" :key="x.id" class="check">
            <input v-model="editing.item_ids" type="checkbox" :value="x.id" data-testid="pk-item" />{{ pick(x.name, x.name_en) }} <span class="muted small">{{ m(x.price) }}</span></label></div>
          <small class="muted">{{ t('pk.f.items_hint') }}</small></div>
        <div class="g3">
          <label class="field"><span>{{ t('pk.f.uses') }}</span><input v-model.number="editing.uses" type="number" min="1" max="1000" required data-testid="pk-uses" /></label>
          <label class="field"><span>{{ t('pk.f.price') }} ({{ currencySymbol(cur) }})</span><input v-model="editing.price" inputmode="decimal" required data-testid="pk-price" /></label>
          <label class="field"><span>{{ t('pk.f.valid') }}</span><input v-model="editing.valid_days" inputmode="numeric" :placeholder="t('pk.never')" data-testid="pk-valid" /></label>
        </div>
        <small class="muted">{{ t('pk.f.valid_hint') }}</small>
        <label class="field"><span>{{ t('pk.f.unit') }} ({{ currencySymbol(cur) }})</span>
          <input v-model="editing.unit_value" inputmode="decimal" :placeholder="firstPrice ? String(toMajor(firstPrice)) : ''" /><small class="muted">{{ t('pk.f.unit_hint') }}</small></label>
        <div v-if="editing.uses > 0 && editing.price" class="small">{{ t('pk.per_use', { amt: m(perUse({ price: toMinor(editing.price), uses: editing.uses })) }) }}</div>
        <label class="check"><input v-model="editing.on" type="checkbox" />{{ t('pk.f.on') }}</label>
        <div v-if="formErr" class="banner bad small" data-testid="pk-form-error">{{ formErr }}</div>
      </div>
      <div class="ce-f">
        <button type="button" class="btn" @click="editing = null">{{ t('pk.f.cancel') }}</button>
        <button class="btn primary" :disabled="saving || !editing.item_ids.length" data-testid="pk-save">{{ t('pk.f.save') }}</button>
      </div>
    </form>
  </div>

  <div v-if="back.card" class="ce-mask center" @click.self="back.card = null">
    <div class="dlg" data-testid="pk-back-sheet">
      <div class="ce-h"><h2>{{ t('pk.r.title', { name: pick(back.card.name, back.card.name_en) }) }}</h2><button type="button" class="x" @click="back.card = null">✕</button></div>
      <div class="ce-b">
        <div class="small muted">{{ back.card.phone }} · {{ usesText(back.card) }}</div>
        <div class="lbl">{{ t('pk.r.reason') }}</div>
        <div class="chs">
          <button v-for="r in ['customer', 'store', 'cooling']" :key="r" type="button" class="ch" :class="{ on: back.reason === r }" data-testid="pk-back-reason"
            @click="setReason(r)">{{ t('pk.r.' + r) }}</button></div>
        <div v-if="back.reason !== 'cooling'" class="small muted">{{ t('pk.r.rule_' + back.reason) }}</div>
        <div v-if="back.quote" class="big" data-testid="pk-back-quote">{{ t('pk.r.quote', { p: m(back.quote.principal), u: m(back.quote.used), paid: m(back.quote.paid), kept: m(back.quote.kept) }) }}</div>
        <div class="lbl">{{ t('pk.r.way') }}</div>
        <div class="chs"><button v-for="x in payTypes" :key="x" type="button" class="ch" :class="{ on: back.payType === x }" @click="back.payType = x">{{ t('pk.pt.' + x) }}</button></div>
        <label class="field"><span>{{ t('pk.r.note') }}</span><input v-model="back.note" maxlength="200" :placeholder="t('pk.r.note_ph')" data-testid="pk-back-note" /></label>
        <div v-if="back.err" class="banner bad small" data-testid="pk-back-error">{{ back.err }}</div>
      </div>
      <div class="ce-f">
        <button type="button" class="btn" @click="back.card = null">{{ t('pk.f.cancel') }}</button>
        <button class="btn primary" :disabled="back.busy || !back.quote || !back.note.trim()" data-testid="pk-back-ok" @click="giveBack()">
          {{ !can('stored.cashout') ? '🔒 ' : '' }}{{ t('pk.r.ok', { amt: m(back.quote?.paid ?? 0) }) }}</button>
      </div>
    </div>
  </div>
  <ApproveDialog v-if="approving" :branch-id="bid" perm="stored.cashout" :what="t('pk.r.btn')"
    @approved="tok => { approving = false; giveBack({ 'X-Approval': tok }) }" @close="approving = false" />
  </div>
</template>

<style scoped>
.plans { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 10px; }
.plan { border: 1px solid var(--line); border-radius: 12px; padding: 12px; background: #fffaf2; display: grid; gap: 4px; align-content: start; }
.plan.off { opacity: .6; }
.plan .nm { font-size: 15px; }
.plan .price b { font-size: 20px; color: var(--brand, #a02c20); }
.plan .save { color: var(--brand, #a02c20); }
.plan .btn { justify-self: start; margin-top: 4px; }
.row { display: flex; gap: 8px; align-items: center; }
.between { justify-content: space-between; }
td.acts { white-space: nowrap; }
tr.log td { background: #fbf7ef; }
.gone { text-decoration: line-through; opacity: .6; }
.ce-mask { position: fixed; inset: 0; background: rgba(30, 20, 10, .35); z-index: 50; display: flex; justify-content: flex-end; }
.ce-mask.center { align-items: center; justify-content: center; padding: 16px; }
.ce, .dlg { width: min(560px, 100vw); background: #fff; display: flex; flex-direction: column; }
.ce { height: 100%; box-shadow: -8px 0 30px rgba(0, 0, 0, .18); }
.dlg { border-radius: 14px; max-height: calc(100vh - 32px); overflow: hidden; }
.ce-h { display: flex; align-items: center; padding: 14px 18px; border-bottom: 1px solid var(--line); }
.ce-h h2 { margin: 0; font-size: 17px; flex: 1; min-width: 0; overflow-wrap: anywhere; }
.ce-h .x { border: 0; background: none; font-size: 18px; cursor: pointer; color: var(--muted); }
.ce-b { flex: 1; overflow: auto; padding: 14px 18px; display: grid; gap: 10px; align-content: start; }
.ce-f { display: flex; justify-content: flex-end; gap: 10px; padding: 12px 18px calc(12px + env(safe-area-inset-bottom)); border-top: 1px solid var(--line); }
.g3 { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 0 10px; }
.items { display: flex; flex-wrap: wrap; gap: 6px 14px; }
.check { display: inline-flex; align-items: center; gap: 6px; }
.lbl { font-size: 13px; color: var(--muted); }
.chs { display: flex; flex-wrap: wrap; gap: 8px; }
.ch { border: 1px solid var(--line); background: #fff; border-radius: 10px; padding: 7px 12px; cursor: pointer; font: inherit; font-size: 14px; }
.ch.on { border-color: var(--brand); background: var(--brand-soft, #fdf6f4); box-shadow: 0 0 0 1px var(--brand); }
.big { font-size: 16px; font-weight: 700; color: #2f1810; }
@media (max-width: 560px) { .g3 { grid-template-columns: minmax(0, 1fr); } }
</style>
